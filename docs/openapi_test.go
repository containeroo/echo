package apidocs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

func TestSpecification(t *testing.T) {
	t.Parallel()

	t.Run("deployment URL includes route prefix", func(t *testing.T) {
		t.Parallel()

		data, err := Specification("https://echo.example.org/hb/")
		require.NoError(t, err)

		var doc struct {
			// Servers lists the API base URLs declared in the specification.
			Servers []apiServer `yaml:"servers"`
			// Paths maps documented paths to their operations.
			Paths map[string]yaml.Node `yaml:"paths"`
		}
		require.NoError(t, yaml.Load(data, &doc))
		require.Len(t, doc.Servers, 1)
		assert.Equal(t, "https://echo.example.org/hb/api/v1", doc.Servers[0].URL)
		assert.Contains(t, doc.Paths, "/groups/{group}/signals/{id}")
	})

	t.Run("default deployment and independent calls", func(t *testing.T) {
		t.Parallel()

		_, err := Specification("/first")
		require.NoError(t, err)

		data, err := Specification("")
		require.NoError(t, err)

		var doc struct {
			// Servers lists the API base URLs declared in the specification.
			Servers []apiServer `yaml:"servers"`
		}
		require.NoError(t, yaml.Load(data, &doc))
		require.Len(t, doc.Servers, 1)
		assert.Equal(t, "/api/v1", doc.Servers[0].URL)
	})
}
