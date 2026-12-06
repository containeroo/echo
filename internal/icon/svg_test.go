package icon

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// svgRoot opens a namespaced SVG for validation tests.
const svgRoot = `<svg xmlns="http://www.w3.org/2000/svg">`

func TestValidateSVG(t *testing.T) {
	t.Parallel()

	t.Run("preserves original artwork including CSS and metadata", func(t *testing.T) {
		t.Parallel()
		data := []byte("\xef\xbb\xbf" + `<?xml version="1.0" encoding="UTF-8"?>` + svgRoot + `
  <!-- Original artwork -->
  <metadata><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description/></rdf:RDF></metadata>
  <style>.paint { fill: url(#paint); }</style>
  <defs><linearGradient id="paint"><stop stop-color="#fff"/></linearGradient><linearGradient href="#paint" id="copy"/><clipPath id="clip"><circle r="8"/></clipPath></defs>
  <script>/* content is not sanitized */</script>
  <rect class="paint" style="opacity: .8" clip-path="url(#clip)" width="24" height="24"/>
</svg>` + "\n")
		validated, err := ValidateSVG(data)
		require.NoError(t, err)
		assert.Equal(t, data, validated)
		stored, kind, err := Normalize(data)
		require.NoError(t, err)
		assert.Equal(t, SVGType, kind)
		assert.Equal(t, data, stored)
	})

	t.Run("rejects invalid documents", func(t *testing.T) {
		t.Parallel()
		_, err := ValidateSVG([]byte(`<!DOCTYPE svg>` + svgRoot + `</svg>`))
		require.Error(t, err)
		_, err = ValidateSVG([]byte(`<?xml-stylesheet href="external.css"?>` + svgRoot + `</svg>`))
		require.Error(t, err)
		_, err = ValidateSVG([]byte(svgRoot + `</svg>` + svgRoot + `</svg>`))
		require.Error(t, err)
		_, err = ValidateSVG([]byte(svgRoot + `<g></svg>`))
		require.Error(t, err)
		_, err = ValidateSVG([]byte(svgRoot + `</svg>extra`))
		require.Error(t, err)
		_, err = ValidateSVG([]byte(`<svg/>`))
		require.Error(t, err)
	})

	t.Run("bounds file size nesting and element count", func(t *testing.T) {
		t.Parallel()
		_, err := ValidateSVG([]byte(strings.Repeat(" ", MaxSVGBytes+1)))
		require.Error(t, err)
		_, err = ValidateSVG([]byte(svgRoot + strings.Repeat("<path/>", maxSVGElements) + `</svg>`))
		require.Error(t, err)
		_, err = ValidateSVG([]byte(svgRoot + strings.Repeat("<g>", maxSVGDepth) + strings.Repeat("</g>", maxSVGDepth) + `</svg>`))
		require.Error(t, err)
	})
}
