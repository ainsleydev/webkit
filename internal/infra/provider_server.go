package infra

import (
	"context"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-plugin"
	"github.com/hashicorp/terraform-exec/tfexec"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6/tf6server"
	testinginterface "github.com/mitchellh/go-testing-interface"
	"github.com/pkg/errors"

	"github.com/ainsleydev/webkit/internal/infra/peekaping/provider"
)

// peekapingProviderAddress is the address the Peekaping provider is served
// under. It matches the original tafaust/peekaping registry provider so
// existing Terraform state keeps working without a replace-provider step.
const peekapingProviderAddress = "registry.terraform.io/tafaust/peekaping"

// providerStartTimeout is how long to wait for an in-process provider to
// report that it is ready to accept connections.
const providerStartTimeout = 10 * time.Second

// providerServer runs Terraform providers inside the WebKit process and
// tells Terraform to use them instead of downloading them from a registry.
//
// Terraform calls these "unmanaged" providers: init skips installing them
// and they are left out of the dependency lock file.
type providerServer struct {
	reattach tfexec.ReattachInfo
	cancel   context.CancelFunc
	closed   chan struct{}
}

// startProviderServer starts the in-process Peekaping provider and waits
// until it is ready.
//
// Returns an error if the provider fails to start in time.
func startProviderServer(ctx context.Context) (*providerServer, error) {
	ctx, cancel := context.WithCancel(ctx)
	configCh := make(chan *plugin.ReattachConfig, 1)
	closeCh := make(chan struct{})
	errCh := make(chan error, 1)

	go func() {
		errCh <- tf6server.Serve(
			peekapingProviderAddress,
			providerserver.NewProtocol6(provider.New("webkit")()),
			tf6server.WithDebug(ctx, configCh, closeCh),
			// Without these, go-plugin and the provider write JSON trace logs
			// straight to WebKit's stderr. Terraform normally captures and
			// filters a provider's output, but in-process there's nothing in
			// between. The sink applies Terraform's own rules instead: silent
			// unless TF_LOG is set, and written to TF_LOG_PATH when given.
			tf6server.WithGoPluginLogger(hclog.NewNullLogger()),
			tf6server.WithLoggingSink(&testinginterface.RuntimeT{}),
		)
	}()

	select {
	case cfg := <-configCh:
		return &providerServer{
			reattach: tfexec.ReattachInfo{
				peekapingProviderAddress: tfexec.ReattachConfig{
					Protocol:        string(cfg.Protocol),
					ProtocolVersion: cfg.ProtocolVersion,
					Pid:             cfg.Pid,
					Test:            cfg.Test,
					Addr: tfexec.ReattachConfigAddr{
						Network: cfg.Addr.Network(),
						String:  cfg.Addr.String(),
					},
				},
			},
			cancel: cancel,
			closed: closeCh,
		}, nil
	case err := <-errCh:
		cancel()
		if err == nil {
			err = errors.New("provider server exited before it was ready")
		}
		return nil, errors.Wrap(err, "starting peekaping provider")
	case <-time.After(providerStartTimeout):
		cancel()
		return nil, errors.New("timed out starting peekaping provider")
	}
}

// Stop shuts the provider server down and waits for it to exit.
func (s *providerServer) Stop() {
	if s == nil {
		return
	}
	s.cancel()
	select {
	case <-s.closed:
	case <-time.After(providerStartTimeout):
	}
}
