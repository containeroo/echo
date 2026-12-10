package apitoken

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerate(t *testing.T) {
	t.Parallel()

	t.Run("random opaque token", func(t *testing.T) {
		t.Parallel()

		first, digest, err := Generate()
		require.NoError(t, err)

		second, _, err := Generate()
		require.NoError(t, err)
		assert.NotEqual(t, first, second)
		assert.Len(t, digest, 32)
		assert.Len(t, first, 48)

		got, err := DigestBearer([]string{"Bearer " + first})
		require.NoError(t, err)
		assert.Equal(t, digest, got)
	})

	t.Run("wrong scheme", func(t *testing.T) {
		t.Parallel()

		token, _, err := Generate()
		require.NoError(t, err)

		_, err = DigestBearer([]string{"Basic " + token})
		assert.ErrorIs(t, err, ErrCredentials)
	})

	t.Run("multiple authorization headers", func(t *testing.T) {
		t.Parallel()

		token, _, err := Generate()
		require.NoError(t, err)

		_, err = DigestBearer([]string{"Bearer " + token, "Bearer " + token})
		assert.ErrorIs(t, err, ErrCredentials)
	})

	t.Run("non API credential", func(t *testing.T) {
		t.Parallel()

		_, err := DigestBearer([]string{"Bearer AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"})
		assert.ErrorIs(t, err, ErrCredentials)
	})
}

func TestInputValidate(t *testing.T) {
	t.Parallel()

	t.Run("personal selected scope", func(t *testing.T) {
		t.Parallel()

		validationErr := (Input{
			Kind:     Personal,
			Name:     "Script",
			GroupIDs: []string{"hq"},
		}).Validate(time.Now())
		assert.NoError(t, validationErr)
	})

	t.Run("personal all scope", func(t *testing.T) {
		t.Parallel()

		validationErr := (Input{
			Kind:      Personal,
			Name:      "Script",
			AllGroups: true,
		}).Validate(time.Now())
		assert.NoError(t, validationErr)
	})

	t.Run("personal missing scope", func(t *testing.T) {
		t.Parallel()

		validationErr := (Input{Kind: Personal, Name: "Script"}).Validate(time.Now())
		assert.ErrorIs(t, validationErr, ErrInvalid)
	})

	t.Run("ambiguous scope", func(t *testing.T) {
		t.Parallel()

		validationErr := (Input{
			Kind:      Personal,
			Name:      "Script",
			AllGroups: true,
			GroupIDs:  []string{"hq"},
		}).Validate(time.Now())
		assert.ErrorIs(t, validationErr, ErrInvalid)
	})

	t.Run("group scope", func(t *testing.T) {
		t.Parallel()

		validationErr := (Input{
			Kind:    Group,
			Name:    "Terraform",
			GroupID: "hq",
		}).Validate(time.Now())
		assert.NoError(t, validationErr)
	})

	t.Run("instance scope", func(t *testing.T) {
		t.Parallel()

		validationErr := (Input{Kind: Instance, Name: "Terraform"}).Validate(time.Now())
		assert.NoError(t, validationErr)
	})

	t.Run("administrator oversight is not a token owner", func(t *testing.T) {
		t.Parallel()

		assert.ErrorIs(t, (Input{Kind: AllKinds, Name: "Script"}).Validate(time.Now()), ErrInvalid)
	})

	t.Run("instance cannot select group", func(t *testing.T) {
		t.Parallel()

		validationErr := (Input{
			Kind:    Instance,
			Name:    "Terraform",
			GroupID: "hq",
		}).Validate(time.Now())
		assert.ErrorIs(t, validationErr, ErrInvalid)
	})

	t.Run("expired token", func(t *testing.T) {
		t.Parallel()

		expired := time.Now().Add(-time.Hour)
		validationErr := (Input{
			Kind:      Instance,
			Name:      "Terraform",
			ExpiresAt: &expired,
		}).Validate(time.Now())
		assert.ErrorIs(t, validationErr, ErrInvalid)
	})
}

func TestExpired(t *testing.T) {
	t.Parallel()
	t.Run("no expiration", func(t *testing.T) { t.Parallel(); assert.False(t, (Entry{}).Expired()) })
	t.Run("past expiration", func(t *testing.T) {
		t.Parallel()
		past := time.Now().Add(-time.Hour)
		assert.True(t, (Entry{ExpiresAt: &past}).Expired())
	})
	t.Run("future expiration", func(t *testing.T) {
		t.Parallel()
		future := time.Now().Add(time.Hour)
		assert.False(t, (Entry{ExpiresAt: &future}).Expired())
	})
}
