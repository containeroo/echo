package icon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeRaster(t *testing.T) {
	t.Parallel()
	t.Run("preserves alpha and scales proportionally", func(t *testing.T) {
		t.Parallel()
		src := image.NewNRGBA(image.Rect(0, 0, 256, 128))
		src.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 128})
		var data bytes.Buffer
		require.NoError(t, png.Encode(&data, src))
		normalized, kind, err := Normalize(data.Bytes())
		require.NoError(t, err)
		assert.Equal(t, PNGType, kind)
		result, err := png.Decode(bytes.NewReader(normalized))
		require.NoError(t, err)
		assert.Equal(t, image.Rect(0, 0, 128, 64), result.Bounds())
		_, _, _, a := result.At(0, 0).RGBA()
		assert.Equal(t, uint32(32896), a)
		_, _, _, a = result.At(1, 0).RGBA()
		assert.Zero(t, a)
	})
	t.Run("rejects oversized decoded dimensions", func(t *testing.T) {
		t.Parallel()
		var data bytes.Buffer
		require.NoError(t, png.Encode(&data, image.NewNRGBA(image.Rect(0, 0, 2049, 1))))
		_, _, err := Normalize(data.Bytes())
		require.Error(t, err)
	})
}
