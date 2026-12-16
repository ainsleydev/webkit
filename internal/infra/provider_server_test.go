package infra

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartProviderServer(t *testing.T) {
	t.Parallel()

	t.Run("Serves peekaping under registry address", func(t *testing.T) {
		t.Parallel()

		got, err := startProviderServer(t.Context())
		require.NoError(t, err)
		defer got.Stop()

		cfg, ok := got.reattach[peekapingProviderAddress]
		require.True(t, ok)
		assert.Equal(t, "grpc", cfg.Protocol)
		assert.Equal(t, 6, cfg.ProtocolVersion)
		assert.NotEmpty(t, cfg.Addr.String)
	})

	t.Run("Stop closes the server", func(t *testing.T) {
		t.Parallel()

		got, err := startProviderServer(t.Context())
		require.NoError(t, err)

		got.Stop()
		_, open := <-got.closed
		assert.False(t, open)
	})

	t.Run("Stop on nil server is a no-op", func(t *testing.T) {
		t.Parallel()

		var got *providerServer
		assert.NotPanics(t, got.Stop)
	})
}

func TestTerraform_Reattach(t *testing.T) {
	t.Parallel()

	t.Run("Nil without providers", func(t *testing.T) {
		t.Parallel()

		tf := &Terraform{}
		assert.Nil(t, tf.reattach())
	})

	t.Run("Set with providers", func(t *testing.T) {
		t.Parallel()

		providers, err := startProviderServer(t.Context())
		require.NoError(t, err)
		defer providers.Stop()

		tf := &Terraform{providers: providers}
		assert.NotNil(t, tf.reattach())
	})
}
