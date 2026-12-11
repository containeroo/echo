package signal

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInvalidField(t *testing.T) {
	t.Parallel()

	err := InvalidField("title", "Enter a title.")
	require.ErrorIs(t, err, ErrInvalid)

	var field *FieldError
	require.ErrorAs(t, err, &field)
	assert.Equal(t, "title", field.Field)
	assert.EqualError(t, field, "Enter a title.")
}
