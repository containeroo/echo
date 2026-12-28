package configuration

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
)

// validKey accepts short lowercase configuration identities and reserves the global namespace.
func validKey(name string) bool { return name != "global" && secret.ValidName(name) }

// Validate sorts resources deterministically, rejects conflicts, checks references and validates local domain constraints.
func (c *Configuration) Validate() error {
	slices.SortFunc(c.Groups, func(a, b Group) int { return compareIdentity(a.Identity, b.Identity) })
	slices.SortFunc(c.Secrets, func(a, b Secret) int { return compareIdentity(a.Identity, b.Identity) })
	slices.SortFunc(c.Receivers, func(a, b Receiver) int { return compareIdentity(a.Identity, b.Identity) })
	slices.SortFunc(c.Signals, func(a, b Signal) int { return compareIdentity(a.Identity, b.Identity) })

	groups, err := validateGroups(c.Groups)
	if err != nil {
		return err
	}

	if err := validateSecrets(c.Secrets, groups); err != nil {
		return err
	}

	receivers, err := validateReceivers(c.Receivers, groups)
	if err != nil {
		return err
	}

	return validateSignals(c.Signals, groups, receivers)
}

// validateRevision accepts omitted revisions or positive integers.
func validateRevision(revision *int64) error {
	if revision != nil && *revision <= 0 {
		return errors.New("metadata.revision must be positive")
	}
	return nil
}

// compareIdentity orders scope before resource key, independent of file order.
func compareIdentity(a, b Identity) int {
	return cmp.Or(cmp.Compare(a.Group, b.Group), cmp.Compare(a.Name, b.Name))
}

// key identifies a resource within one kind and scope.
func (i Identity) key() string { return i.Group + "/" + i.Name }

// checkIdentity validates scoped uniqueness and group references.
func checkIdentity(i Identity, seen map[string]bool, groups map[string]bool) error {
	if err := validateRevision(i.Revision); err != nil {
		return err
	}

	if !validKey(i.Name) || (i.Group != "" && !groups[i.Group]) {
		return errors.New("invalid resource identity or unknown group")
	}

	if seen[i.key()] {
		return errors.New("duplicate resource identity")
	}

	seen[i.key()] = true

	return nil
}

// validateGroups checks unique stable keys and display names.
func validateGroups(values []Group) (map[string]bool, error) {
	groups := map[string]bool{}
	names := map[string]bool{}

	for _, g := range values {
		if err := validateRevision(g.Revision); err != nil {
			return nil, fmt.Errorf("%s: %w", g.Origin, err)
		}
		if g.Spec.Icon == icon.Custom || !group.ValidColor(g.Spec.IconColor) || (!group.BuiltinIcon(g.Spec.Icon) && g.Spec.IconColor != "") {
			return nil, fmt.Errorf("%s: use a built-in group icon and an optional #RRGGBB color", g.Origin)
		}
		name := g.Spec.Name
		if !validGroupDefinition(g) || names[name] || groups[g.Name] {
			return nil, fmt.Errorf("%s: invalid or duplicate group", g.Origin)
		}

		groups[g.Name], names[name] = true, true
	}

	return groups, nil
}

// validGroupDefinition checks the YAML identity and requires a normalized display name.
func validGroupDefinition(g Group) bool {
	return validKey(g.Name) && g.Group == "" &&
		group.ValidName(g.Spec.Name) && strings.TrimSpace(g.Spec.Name) == g.Spec.Name
}

// validateSecrets validates scope, uniqueness and allowed external bindings.
func validateSecrets(values []Secret, groups map[string]bool) error {
	seen := map[string]bool{}

	for _, v := range values {
		if err := checkIdentity(v.Identity, seen, groups); err != nil {
			return fmt.Errorf("%s: %w", v.Origin, err)
		}

		if _, err := v.Spec.Input(v.Name); err != nil {
			return fmt.Errorf("%s: invalid secret binding", v.Origin)
		}
	}

	return nil
}

// validateReceivers checks scoped identity and basic resource kind and icon constraints.
func validateReceivers(values []Receiver, groups map[string]bool) (map[string]bool, error) {
	seen := map[string]bool{}

	for _, v := range values {
		if err := checkIdentity(v.Identity, seen, groups); err != nil {
			return nil, fmt.Errorf("%s: %w", v.Origin, err)
		}

		if !v.Spec.Kind.Valid() {
			return nil, fmt.Errorf("%s: invalid receiver kind", v.Origin)
		}

		if v.Spec.Icon == icon.Custom {
			return nil, fmt.Errorf("%s: custom uploaded icons are not supported in YAML", v.Origin)
		}
	}

	return seen, nil
}

// validateSignals verifies resolved credential bindings and validates all declared receiver references.
func validateSignals(values []Signal, groups, receivers map[string]bool) error {
	seen := map[string]bool{}

	for i := range values {
		v := &values[i]
		if v.Group == "" {
			return fmt.Errorf("%s: signal requires group", v.Origin)
		}

		if err := checkIdentity(v.Identity, seen, groups); err != nil {
			return fmt.Errorf("%s: %w", v.Origin, err)
		}

		if v.Spec.PingToken != nil && len(v.TokenDigest) != sha256.Size {
			return fmt.Errorf("%s: missing resolved ping token digest", v.Origin)
		}

		if _, err := v.SaveRequest(); err != nil {
			return fmt.Errorf("%s: %w", v.Origin, err)
		}

		slices.Sort(v.Spec.Receivers)

		if err := validateReferences(*v, receivers); err != nil {
			return fmt.Errorf("%s: %w", v.Origin, err)
		}
	}

	return nil
}

// validateReferences rejects missing and duplicate receiver references.
func validateReferences(v Signal, receivers map[string]bool) error {
	seen := map[string]bool{}

	for _, ref := range v.Spec.Receivers {
		group, name := ReceiverReference(v.Group, ref)
		key := group + "/" + name
		if !receivers[key] || seen[key] {
			return errors.New("unknown or duplicate receiver reference")
		}

		seen[key] = true
	}

	return nil
}

// validateReceiverInputs applies the existing application-level delivery validator to every definition before persistence.
func (c Configuration) validateReceiverInputs(validate func(signal.Receiver) error) error {
	for _, v := range c.Receivers {
		if err := validate(v.Spec.Record()); err != nil {
			return fmt.Errorf("%s: invalid receiver configuration", v.Origin)
		}
	}
	return nil
}
