package signal

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPresetMetadata(t *testing.T) {
	t.Parallel()

	t.Run("valid schema is preserved across JSON round trip", func(t *testing.T) {
		t.Parallel()

		original := PresetMetadata{
			Name:        "Example",
			Description: "Saved integration",
			Vars: map[string]VariableDefinition{
				"color": {
					Type:    "color",
					Default: "#A30200",
					Order:   10,
				},
				"channel": {
					Label:       "Channel",
					Required:    true,
					Placeholder: "Channel ID",
				},
				"mode": {
					Type:    "select",
					Default: "short",
					Options: []VariableOption{
						{
							Value: "short",
							Label: "Short",
						},
						{
							Value: "long",
							Label: "Long",
						},
					},
				},
				"enabled": {Type: "boolean", Default: "false"},
				"count":   {Type: "number", Default: "1.5"},
				"notes":   {Type: "textarea"},
			},
		}
		require.NoError(t, original.Validate())

		encoded, err := original.JSON()
		require.NoError(t, err)

		var decoded PresetMetadata
		require.NoError(t, json.Unmarshal([]byte(encoded), &decoded))
		assert.Equal(t, original, decoded)
	})

	t.Run("rejects unknown control", func(t *testing.T) {
		t.Parallel()

		validationErr := (PresetMetadata{
			Vars: map[string]VariableDefinition{"field": {Type: "password"}},
		}).Validate()
		require.ErrorIs(t, validationErr, ErrInvalid)
	})

	t.Run("rejects invalid color default", func(t *testing.T) {
		t.Parallel()

		validationErr := (PresetMetadata{
			Vars: map[string]VariableDefinition{
				"color": {
					Type:    "color",
					Default: "red",
				},
			},
		}).Validate()
		require.ErrorIs(t, validationErr, ErrInvalid)
	})

	t.Run("rejects duplicate options", func(t *testing.T) {
		t.Parallel()

		validationErr := (PresetMetadata{
			Vars: map[string]VariableDefinition{
				"mode": {
					Type: "select",
					Options: []VariableOption{
						{
							Value: "one",
						},
						{
							Value: "one",
						},
					},
				},
			},
		}).Validate()
		require.ErrorIs(t, validationErr, ErrInvalid)
	})

	t.Run("rejects negative order", func(t *testing.T) {
		t.Parallel()

		validationErr := (PresetMetadata{Vars: map[string]VariableDefinition{"field": {Order: -1}}}).Validate()
		require.ErrorIs(t, validationErr, ErrInvalid)
	})
}

func TestValidatePresetVariables(t *testing.T) {
	t.Parallel()

	t.Run("required fields must be nonempty", func(t *testing.T) {
		t.Parallel()

		cfg := ReceiverSettings{
			PresetMetadata: &PresetMetadata{
				Vars: map[string]VariableDefinition{
					"channel": {
						Required: true,
					},
				},
			},
		}
		require.ErrorIs(t, ValidatePresetVariables(cfg), ErrInvalid)

		cfg.Vars = map[string]string{"channel": "C123"}
		require.NoError(t, ValidatePresetVariables(cfg))
	})

	t.Run("boolean false is a valid required string", func(t *testing.T) {
		t.Parallel()

		cfg := ReceiverSettings{
			PresetMetadata: &PresetMetadata{
				Vars: map[string]VariableDefinition{
					"enabled": {
						Type:     "boolean",
						Required: true,
					},
				},
			},
			Vars: map[string]string{
				"enabled": "false",
			},
		}
		require.NoError(t, ValidatePresetVariables(cfg))

		cfg.Vars["enabled"] = "no"
		require.ErrorIs(t, ValidatePresetVariables(cfg), ErrInvalid)
	})

	t.Run("numbers reject nonfinite or nonnumeric input", func(t *testing.T) {
		t.Parallel()

		cfg := ReceiverSettings{
			PresetMetadata: &PresetMetadata{
				Vars: map[string]VariableDefinition{
					"count": {
						Type: "number",
					},
				},
			},
			Vars: map[string]string{
				"count": "-1.25e2",
			},
		}
		require.NoError(t, ValidatePresetVariables(cfg))

		cfg.Vars["count"] = "NaN"
		require.ErrorIs(t, ValidatePresetVariables(cfg), ErrInvalid)

		cfg.Vars["count"] = "0x1p2"
		require.ErrorIs(t, ValidatePresetVariables(cfg), ErrInvalid)
	})

	t.Run("select restricts values to declared choices", func(t *testing.T) {
		t.Parallel()

		cfg := ReceiverSettings{
			PresetMetadata: &PresetMetadata{
				Vars: map[string]VariableDefinition{
					"mode": {
						Type: "select",
						Options: []VariableOption{
							{
								Value: "short",
							},
						},
					},
				},
			},
			Vars: map[string]string{
				"mode": "long",
			},
		}
		require.ErrorIs(t, ValidatePresetVariables(cfg), ErrInvalid)

		cfg.Vars["mode"] = "short"
		require.NoError(t, ValidatePresetVariables(cfg))
	})

	t.Run("optional fields and arbitrary custom variables remain supported", func(t *testing.T) {
		t.Parallel()

		cfg := ReceiverSettings{
			PresetMetadata: &PresetMetadata{
				Vars: map[string]VariableDefinition{
					"color": {
						Type: "color",
					},
				},
			},
			Vars: map[string]string{
				"color":  "",
				"custom": "value",
			},
		}
		require.NoError(t, ValidatePresetVariables(cfg))

		cfg.Vars["color"] = "invalid"
		require.ErrorIs(t, ValidatePresetVariables(cfg), ErrInvalid)
	})
}

func TestValidPresetNumber(t *testing.T) {
	t.Parallel()

	t.Run("accepts decimal values", func(t *testing.T) {
		t.Parallel()

		assert.True(t, validPresetNumber("0"))
		assert.True(t, validPresetNumber("-12"))
		assert.True(t, validPresetNumber("001"))
		assert.True(t, validPresetNumber("1.25"))
		assert.True(t, validPresetNumber(".5"))
		assert.True(t, validPresetNumber("-.5"))
	})

	t.Run("accepts decimal exponents", func(t *testing.T) {
		t.Parallel()

		assert.True(t, validPresetNumber("-1.25e2"))
		assert.True(t, validPresetNumber("1E+3"))
		assert.True(t, validPresetNumber(".5e-2"))
	})

	t.Run("rejects Go-specific numeric forms", func(t *testing.T) {
		t.Parallel()

		assert.False(t, validPresetNumber("+1"))
		assert.False(t, validPresetNumber("0x1p2"))
		assert.False(t, validPresetNumber("1_000"))
		assert.False(t, validPresetNumber("1."))
		assert.False(t, validPresetNumber("1.e2"))
		assert.False(t, validPresetNumber("1.E2"))
	})

	t.Run("rejects malformed or nonfinite values", func(t *testing.T) {
		t.Parallel()

		assert.False(t, validPresetNumber(""))
		assert.False(t, validPresetNumber(" 1"))
		assert.False(t, validPresetNumber("1 "))
		assert.False(t, validPresetNumber("1e"))
		assert.False(t, validPresetNumber("1e+"))
		assert.False(t, validPresetNumber("1.2.3"))
		assert.False(t, validPresetNumber("NaN"))
		assert.False(t, validPresetNumber("Inf"))
		assert.False(t, validPresetNumber("-Infinity"))
		assert.False(t, validPresetNumber("1e309"))
	})
}
