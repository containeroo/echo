package endpoint

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/status"
)

func TestBadgeDesign(t *testing.T) {
	t.Parallel()

	t.Run("width reflects glyphs and value", func(t *testing.T) {
		t.Parallel()
		thin := stateBadge.design(status.Summary{Label: "iii", State: "active"})
		wide := stateBadge.design(status.Summary{Label: "WWW", State: "active"})
		assert.Greater(t, wide.Width, thin.Width)
		assert.Equal(t, wide.ValueWidth, thin.ValueWidth)
		assert.Greater(t, badgeTextWidth("100.00%"), badgeTextWidth("N/A"))
	})

	t.Run("preview matches escaped public SVG", func(t *testing.T) {
		t.Parallel()
		design := availabilityBadge.design(status.Summary{Label: "Backup & <db>"})
		preview, err := design.preview()
		require.NoError(t, err)

		var svg bytes.Buffer
		require.NoError(t, badgeTemplate.ExecuteTemplate(&svg, "badge", design))
		assert.Equal(t, "data:image/svg+xml;base64,"+base64.StdEncoding.EncodeToString(svg.Bytes()), string(preview))
		assert.Contains(t, svg.String(), "Backup &amp; &lt;db&gt;: N/A")
		assert.Contains(t, svg.String(), `height="20"`)
		assert.Contains(t, svg.String(), `fill="url(#echo-availability-shine)"`)
	})
}
