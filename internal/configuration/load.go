package configuration

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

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
	// Name identifies the resource within its scope.
	Name string `yaml:"name"`
	// Group identifies a group-owned resource.
	Group string `yaml:"group"`
	// Scope explicitly selects global ownership.
	Scope string `yaml:"scope"`
	// Revision is used only by the Configuration manifest.
	Revision int64 `yaml:"revision"`
	// AdoptID optionally adopts a resource with this existing UUID.
	AdoptID string `yaml:"adopt-id"`
	// Adopt explicitly adopts a scoped secret by name.
	Adopt bool `yaml:"adopt"`
	// Spec is decoded strictly into the selected concrete model.
	Spec yaml.Node `yaml:"spec"`
}

// Load reads the directory snapshot, validates every resource and resolves ping credentials.
func Load(directory string) (Configuration, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return Configuration{}, fmt.Errorf("open configuration directory: %w", err)
	}
	defer root.Close() //nolint:errcheck

	// A ConfigMap volume swaps ..data atomically. Pin that directory so the revision and resources come from one projection.
	snapshot, err := projectedSnapshot(root)
	if err != nil {
		return Configuration{}, err
	}
	if snapshot != nil {
		defer snapshot.Close() //nolint:errcheck
		root = snapshot
	}

	cfg, err := readDirectory(root)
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

	return cfg, nil
}

// readDirectory discovers and decodes all visible resource files within the snapshot.
func readDirectory(root *os.Root) (Configuration, error) {
	var cfg Configuration
	var total, documents int
	err := fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if hiddenEntry(name) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil // Kubernetes' ..data and timestamp directories are implementation details.
		}

		if entry.IsDir() || !isYAML(name) {
			return nil
		}

		body, err := readResourceFile(root, name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}

		total += len(body)
		if total > maxDirectoryBytes {
			return errors.New("configuration directory exceeds size limit")
		}

		return cfg.decodeFile(name, body, &documents)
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

// readResourceFile follows only in-root file symlinks and bounds reads.
func readResourceFile(root *os.Root, name string) ([]byte, error) {
	info, err := root.Stat(name)
	if err != nil || !validResourceFile(info) {
		return nil, errors.New("expected a regular YAML file within the configuration directory and size limit")
	}

	file, err := root.Open(name)
	if err != nil {
		return nil, errors.New("open YAML file")
	}
	defer file.Close() //nolint:errcheck

	info, err = file.Stat()
	if err != nil || !validResourceFile(info) {
		return nil, errors.New("expected regular YAML file")
	}

	body, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err != nil || len(body) > maxFileBytes {
		return nil, errors.New("read YAML file within size limit")
	}

	return body, nil
}

// validResourceFile accepts regular files within the configured per-file limit.
func validResourceFile(info fs.FileInfo) bool {
	return info.Mode().IsRegular() && info.Size() <= maxFileBytes
}

// decodeFile loads all documents with strict field and key validation.
func (c *Configuration) decodeFile(name string, body []byte, count *int) error {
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

		if err := c.add(d, origin); err != nil {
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
		if !stringMappingKey(key) || seen[key.Value] {
			return false
		}
		seen[key.Value] = true
	}

	return true
}

// stringMappingKey accepts only scalar keys explicitly resolved as strings.
func stringMappingKey(node *yaml.Node) bool {
	return node.Kind == yaml.ScalarNode && (node.Tag == "!!str" || node.Tag == "tag:yaml.org,2002:str")
}

// add dispatches a validated envelope to its typed definition.
func (c *Configuration) add(d document, origin string) error {
	if d.Version != schemaVersion {
		return fmt.Errorf("unsupported configuration version; expected %d", schemaVersion)
	}

	if d.Kind == "Configuration" {
		return c.addManifest(d)
	}

	if d.Revision != 0 || !validKey(d.Name) {
		return errors.New("resource requires a valid name and no revision")
	}

	if err := validateEnvelope(d); err != nil {
		return err
	}

	id := Identity{
		Name:    d.Name,
		Group:   d.Group,
		AdoptID: d.AdoptID,
		Origin:  origin,
	}

	switch d.Kind {
	case "Group":
		var spec GroupSpec
		if err := decodeSpec(d.Spec, &spec); err != nil {
			return err
		}
		c.Groups = append(c.Groups, Group{Identity: id, Spec: spec})
	case "Secret":
		var spec Binding
		if err := decodeSpec(d.Spec, &spec); err != nil {
			return err
		}
		c.Secrets = append(c.Secrets, Secret{Identity: id, Adopt: d.Adopt, Spec: spec})
	case "Receiver":
		var spec ReceiverSpec
		if err := decodeSpec(d.Spec, &spec); err != nil {
			return err
		}
		c.Receivers = append(c.Receivers, Receiver{Identity: id, Spec: spec})
	case "Signal":
		var spec SignalSpec
		if err := decodeSpec(d.Spec, &spec); err != nil {
			return err
		}
		c.Signals = append(c.Signals, Signal{Identity: id, Spec: spec})
	default:
		return errors.New("unknown resource kind")
	}

	return nil
}

// addManifest accepts exactly one positive revision for the whole directory.
func (c *Configuration) addManifest(d document) error {
	if c.Revision != 0 || !validManifest(d) {
		return errors.New("expected exactly one Configuration manifest with a positive revision and no resource fields")
	}

	c.Revision = d.Revision

	return nil
}

// validManifest accepts a positive revision without resource-specific fields.
func validManifest(d document) bool {
	return d.Revision > 0 && d.Name == "" && d.Group == "" && d.Scope == "" &&
		d.AdoptID == "" && !d.Adopt && d.Spec.Kind == 0
}

// validateEnvelope prevents ambiguous or inappropriate resource scope and adoption fields.
func validateEnvelope(d document) error {
	if !validAdoptionFields(d) {
		return errors.New("invalid resource adoption fields")
	}

	switch d.Kind {
	case "Group":
		if d.Group != "" || d.Scope != "" {
			return errors.New("Group cannot specify group or scope")
		}
	case "Signal":
		if !validKey(d.Group) || d.Scope != "" {
			return errors.New("Signal requires group and cannot specify scope")
		}
	case "Secret", "Receiver":
		if d.Group == "" && d.Scope == "global" {
			return nil
		}
		if !validKey(d.Group) || d.Scope != "" {
			return errors.New("resource requires group or scope: global")
		}
	}

	return nil
}

// validAdoptionFields requires name-based adoption for secrets and ID-based adoption for other resources.
func validAdoptionFields(d document) bool {
	if d.Kind == "Secret" {
		return d.AdoptID == ""
	}

	return !d.Adopt
}
