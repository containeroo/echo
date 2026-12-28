package configuration

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"strings"
	"uuid"

	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
	"go.yaml.in/yaml/v4"
)

const (
	// schemaVersion identifies the supported resource document format.
	schemaVersion = 1
	// maxSpecDepth bounds recursive YAML spec traversal.
	maxSpecDepth = 64
	// maxFileBytes bounds an individual resource file.
	maxFileBytes = 2 * 1024 * 1024
	// maxDirectoryBytes bounds the total resource snapshot.
	maxDirectoryBytes = 16 * 1024 * 1024
	// maxDocuments bounds the number of resources in one configuration.
	maxDocuments = 4096
)

// document is the strict common envelope for every YAML resource.
type document struct {
	// Version identifies the resource schema.
	Version int `yaml:"version"`
	// Kind selects the typed spec.
	Kind string `yaml:"kind"`
	// Metadata contains the resource identity and adoption fields.
	Metadata yaml.Node `yaml:"metadata"`
	// Spec is decoded strictly into the selected concrete model.
	Spec yaml.Node `yaml:"spec"`
}

// groupDocument contains the YAML group display title.
type groupDocument struct {
	// Title overrides the default display title.
	Title string `yaml:"title"`
	// Icon selects a built-in group symbol.
	Icon string `yaml:"icon"`
	// IconColor sets the group symbol color.
	IconColor string `yaml:"icon-color"`
}

// metadata describes identity, scope and explicit adoption in the YAML envelope.
type metadata struct {
	// Name is the stable resource key.
	Name string `yaml:"name"`
	// Group identifies the owning group.
	Group string `yaml:"group"`
	// Scope selects global ownership.
	Scope string `yaml:"scope"`
	// AdoptID selects an existing resource by its immutable ID.
	AdoptID string `yaml:"adopt-id"`
	// Revision optionally protects this resource from stale configurations.
	Revision *int64 `yaml:"revision"`
	// Adopt permits adoption of a secret by name.
	Adopt bool `yaml:"adopt"`
}

// snapshotReader bounds resource and template reads from one pinned directory.
type snapshotReader struct {
	// root is the pinned configuration filesystem.
	root *os.Root
	// total counts bytes read from the snapshot.
	total int
	// catalog contains the existing notification presets.
	catalog presets.Catalog
}

// Load resolves and validates a complete resource snapshot using the supplied receiver validator.
func Load(directory string, catalog presets.Catalog, validate func(signal.Receiver) error) (Configuration, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return Configuration{}, fmt.Errorf("open configuration directory: %w", err)
	}
	defer root.Close() //nolint:errcheck

	// A ConfigMap volume swaps ..data atomically. Pin that directory so resources and templates come from one projection.
	snapshot, err := projectedSnapshot(root)
	if err != nil {
		return Configuration{}, err
	}
	if snapshot != nil {
		defer snapshot.Close() //nolint:errcheck
		root = snapshot
	}

	reader := snapshotReader{root: root, catalog: catalog}
	cfg, err := reader.readDirectory()
	if err != nil {
		return Configuration{}, err
	}

	// Resolve each binding once so reconciliation uses the credential from this snapshot.
	for i := range cfg.Signals {
		resource := &cfg.Signals[i]
		if err := resource.resolveToken(); err != nil {
			return Configuration{}, fmt.Errorf("%s: %w", resource.Origin, err)
		}
	}

	if err := cfg.Validate(); err != nil {
		return Configuration{}, err
	}

	if err := cfg.validateReceiverInputs(validate); err != nil {
		return Configuration{}, err
	}

	return cfg, nil
}

// readDirectory discovers and decodes all visible resource files within the snapshot.
func (r *snapshotReader) readDirectory() (Configuration, error) {
	var cfg Configuration
	var documents int
	err := fs.WalkDir(r.root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		// The template directory is not a resource discovery root.
		if hiddenEntry(name) || name == "templates" {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}

		if entry.IsDir() || !isYAML(name) {
			return nil
		}

		body, err := r.readFile(name, maxFileBytes)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}

		return r.decodeFile(&cfg, name, body, &documents)
	})
	if err != nil {
		return Configuration{}, err
	}

	return cfg, nil
}

// projectedSnapshot opens the current Kubernetes projection as an independent filesystem root.
func projectedSnapshot(root *os.Root) (*os.Root, error) {
	info, err := root.Lstat("..data")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("inspect projected configuration directory")
	}

	if info.Mode()&os.ModeSymlink == 0 {
		return nil, nil
	}

	snapshot, err := root.OpenRoot("..data")
	if err != nil {
		return nil, errors.New("open projected configuration snapshot")
	}

	return snapshot, nil
}

// hiddenEntry identifies hidden files and directories without excluding the walk root.
func hiddenEntry(name string) bool {
	return name != "." && strings.HasPrefix(path.Base(name), ".")
}

// isYAML selects only supported resource file extensions.
func isYAML(name string) bool { return path.Ext(name) == ".yaml" || path.Ext(name) == ".yml" }

// readFile follows only in-root file symlinks and bounds per-file and aggregate reads.
func (r *snapshotReader) readFile(name string, limit int) ([]byte, error) {
	info, err := r.root.Stat(name)
	if err != nil || !validResourceFile(info, limit) {
		return nil, errors.New("expected a regular file within the configuration directory and size limit")
	}

	file, err := r.root.Open(name)
	if err != nil {
		return nil, errors.New("open configuration file")
	}
	defer file.Close() //nolint:errcheck

	info, err = file.Stat()
	if err != nil || !validResourceFile(info, limit) {
		return nil, errors.New("expected regular configuration file")
	}

	body, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil || len(body) > limit {
		return nil, errors.New("read configuration file within size limit")
	}
	r.total += len(body)
	if r.total > maxDirectoryBytes {
		return nil, errors.New("configuration directory exceeds size limit")
	}

	return body, nil
}

// validResourceFile accepts regular files within the configured per-file limit.
func validResourceFile(info fs.FileInfo, limit int) bool {
	return info.Mode().IsRegular() && info.Size() <= int64(limit)
}

// decodeFile loads all documents with strict field and key validation.
func (r *snapshotReader) decodeFile(c *Configuration, name string, body []byte, count *int) error {
	loader, err := yaml.NewLoader(bytes.NewReader(body), yaml.WithKnownFields(), yaml.WithUniqueKeys())
	if err != nil {
		return fmt.Errorf("%s: initialize YAML loader", name)
	}

	for index := 1; ; index++ {
		var d document
		err := loader.Load(&d)
		if errors.Is(err, io.EOF) {
			return nil
		}

		origin := fmt.Sprintf("%s: document %d", name, index)
		if err != nil {
			return fmt.Errorf("%s: invalid YAML, unknown field or duplicate key", origin)
		}

		(*count)++
		if *count > maxDocuments {
			return errors.New("too many configuration documents")
		}

		if err := r.add(c, d, origin); err != nil {
			return fmt.Errorf("%s: %w", origin, err)
		}
	}
}

// decodeSpec applies strict field validation to the concrete spec rather than an untyped map.
func decodeSpec(node yaml.Node, target any) error {
	if node.Kind != yaml.MappingNode {
		return errors.New("spec must be a mapping")
	}

	if !validNode(&node, 0) {
		return errors.New("spec contains duplicate or non-string keys, aliases, anchors or excessive nesting")
	}

	body, err := yaml.Dump(&node)
	if err != nil {
		return errors.New("encode resource spec")
	}

	if err := yaml.Load(body, target, yaml.WithKnownFields(), yaml.WithUniqueKeys()); err != nil {
		return errors.New("invalid spec, unknown field or duplicate key")
	}

	return nil
}

// validNode rejects alias expansion and bounds recursive spec traversal.
func validNode(node *yaml.Node, depth int) bool {
	if !validSpecNode(node, depth) {
		return false
	}

	if node.Kind == yaml.MappingNode && !uniqueMappingKeys(node) {
		return false
	}

	for _, child := range node.Content {
		if !validNode(child, depth+1) {
			return false
		}
	}

	return true
}

// validSpecNode rejects aliases, anchors and excessively nested specs.
func validSpecNode(node *yaml.Node, depth int) bool {
	return depth <= maxSpecDepth && node.Kind != yaml.AliasNode && node.Anchor == ""
}

// uniqueMappingKeys requires scalar string keys and rejects duplicates even inside custom YAML decoders.
func uniqueMappingKeys(node *yaml.Node) bool {
	seen := make(map[string]bool, len(node.Content)/2)

	for i := 0; i < len(node.Content); i += 2 {
		key := node.Content[i]
		if !stringScalar(key) || seen[key.Value] {
			return false
		}
		seen[key.Value] = true
	}

	return true
}

// stringScalar accepts only YAML scalars explicitly resolved as strings.
func stringScalar(node *yaml.Node) bool {
	return node.Kind == yaml.ScalarNode &&
		(node.Tag == "!!str" || node.Tag == "tag:yaml.org,2002:str")
}

// add dispatches a validated envelope to its typed definition.
func (r *snapshotReader) add(c *Configuration, d document, origin string) error {
	m, err := decodeDocumentMetadata(d)
	if err != nil {
		return err
	}

	id := Identity{
		Name:     m.Name,
		Group:    m.Group,
		AdoptID:  m.AdoptID,
		Revision: m.Revision,
		Origin:   origin,
	}

	switch d.Kind {
	case "Group":
		return addGroup(c, id, d.Spec)
	case "Secret":
		return addSecret(c, id, m.Adopt, d.Spec)
	case "Receiver":
		return r.addReceiver(c, id, d.Spec)
	case "Signal":
		return addSignal(c, id, d.Spec)
	default:
		return errors.New("unknown resource kind")
	}
}

// decodeDocumentMetadata validates version, identity, revision and ownership before spec decoding.
func decodeDocumentMetadata(d document) (metadata, error) {
	if d.Version != schemaVersion {
		return metadata{}, fmt.Errorf("unsupported configuration version; expected %d", schemaVersion)
	}

	var m metadata
	if err := decodeSpec(d.Metadata, &m); err != nil {
		return metadata{}, errors.New("invalid metadata, unknown field or duplicate key")
	}
	if !validRevisionNode(d.Metadata) {
		return metadata{}, errors.New("metadata.revision must be a positive integer")
	}

	if !validKey(m.Name) {
		return metadata{}, errors.New("resource requires a valid metadata.name")
	}

	if err := validateEnvelope(d.Kind, m); err != nil {
		return metadata{}, err
	}

	return m, nil
}

// addGroup decodes the group title and appends the resource to the snapshot.
func addGroup(c *Configuration, id Identity, node yaml.Node) error {
	spec, err := decodeGroupSpec(node, id.Name)
	if err != nil {
		return err
	}

	c.Groups = append(c.Groups, Group{Identity: id, Spec: spec})
	return nil
}

// addSecret decodes the credential binding and appends the resource to the snapshot.
func addSecret(c *Configuration, id Identity, adopt bool, node yaml.Node) error {
	var spec Binding
	if err := decodeSpec(node, &spec); err != nil {
		return err
	}

	c.Secrets = append(c.Secrets, Secret{Identity: id, Adopt: adopt, Spec: spec})
	return nil
}

// addReceiver resolves receiver settings and templates from the pinned snapshot.
func (r *snapshotReader) addReceiver(c *Configuration, id Identity, node yaml.Node) error {
	spec, err := r.resolveReceiver(node, id.Name)
	if err != nil {
		return err
	}

	c.Receivers = append(c.Receivers, Receiver{Identity: id, Spec: spec})
	return nil
}

// addSignal decodes signal settings and defaults only an omitted title.
func addSignal(c *Configuration, id Identity, node yaml.Node) error {
	var spec SignalSpec
	if err := decodeSpec(node, &spec); err != nil {
		return err
	}

	spec.Title = displayTitle(node, spec.Title, id.Name)
	c.Signals = append(c.Signals, Signal{Identity: id, Spec: spec})
	return nil
}

// decodeGroupSpec defaults the title even when the entire group spec is omitted.
func decodeGroupSpec(node yaml.Node, name string) (GroupSpec, error) {
	if node.Kind == 0 {
		return GroupSpec{Name: name}, nil
	}
	var input groupDocument
	if err := decodeSpec(node, &input); err != nil {
		return GroupSpec{}, err
	}
	return GroupSpec{Name: displayTitle(node, input.Title, name), Icon: input.Icon, IconColor: input.IconColor}, nil
}

// validRevisionNode rejects coercion of fractional, boolean or string YAML values into integer revisions.
func validRevisionNode(node yaml.Node) bool {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value != "revision" {
			continue
		}

		var value any
		if err := node.Content[i+1].Load(&value); err != nil {
			return false
		}

		switch revision := value.(type) {
		case nil, int, int64:
			return true
		case uint64:
			return revision <= math.MaxInt64
		default:
			return false
		}
	}
	return true
}

// validateEnvelope prevents ambiguous or inappropriate resource scope and adoption fields.
func validateEnvelope(kind string, m metadata) error {
	if !validAdoptionFields(kind, m) {
		return errors.New("invalid resource adoption fields")
	}

	switch kind {
	case "Group":
		if m.Group != "" || m.Scope != "" {
			return errors.New("Group cannot specify group or scope")
		}
	case "Signal":
		if !validKey(m.Group) || m.Scope != "" {
			return errors.New("Signal requires group and cannot specify scope")
		}
	case "Secret", "Receiver":
		if !validScopedResource(m) {
			return errors.New("resource requires group or scope: global")
		}
	}

	return nil
}

// validScopedResource accepts either explicit global ownership or a valid group, never both.
func validScopedResource(m metadata) bool {
	return (m.Group == "" && m.Scope == "global") || (validKey(m.Group) && m.Scope == "")
}

// validAdoptionFields requires name-based adoption for secrets and ID-based adoption for other resources.
func validAdoptionFields(kind string, m metadata) bool {
	if kind == "Secret" {
		return m.AdoptID == ""
	}

	return !m.Adopt && (m.AdoptID == "" || validAdoptionID(m.AdoptID))
}

// validAdoptionID accepts a UUID in standard hyphenated form.
func validAdoptionID(id string) bool {
	if len(id) != 36 {
		return false
	}
	_, err := uuid.Parse(id)
	return err == nil
}

// displayTitle defaults an omitted title, preserving explicit empty values for validation.
func displayTitle(spec yaml.Node, title, name string) string {
	for i := 0; i < len(spec.Content); i += 2 {
		if spec.Content[i].Value == "title" {
			return title
		}
	}
	return name
}
