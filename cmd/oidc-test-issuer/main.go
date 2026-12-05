// Command oidc-test-issuer runs an OpenID Connect provider for end-to-end
// tests. It signs one fixed user in to one client after a button press, with
// authorization codes, PKCE S256 and RS256 ID tokens. It has no passwords, so
// anyone who can reach it can sign in: never expose it beyond a test machine.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	if err := run(os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "oidc-test-issuer: %v\n", err)
		os.Exit(1)
	}
}

type options struct {
	listen      string
	healthcheck bool
	cfg         issuerConfig
}

func parseOptions(args []string, output io.Writer) (options, error) {
	var opts options
	var redirectURIs string
	flags := flag.NewFlagSet("oidc-test-issuer", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVar(&opts.listen, "listen", "127.0.0.1:9000", "address to listen on")
	flags.BoolVar(&opts.healthcheck, "healthcheck", false, "fetch the issuer's discovery document and exit 0 if it answers")
	flags.StringVar(&opts.cfg.IssuerURL, "issuer", "http://localhost:9000", "issuer URL, as the relying party and the browser reach it")
	flags.StringVar(&opts.cfg.ClientID, "client-id", "lit-ledger-e2e", "the one client ID the issuer accepts")
	flags.StringVar(&redirectURIs, "redirect-uris", "http://localhost:8080/auth/callback,litledger:///auth/callback", "comma-separated redirect URIs registered for the client")
	flags.StringVar(&opts.cfg.Subject, "subject", "e2e-reader", "subject claim of the test user")
	flags.StringVar(&opts.cfg.Email, "email", "reader@example.test", "verified email claim of the test user")
	flags.StringVar(&opts.cfg.Name, "name", "E2E Reader", "name claim of the test user")
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	if flags.NArg() > 0 {
		return options{}, fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	for _, redirectURI := range strings.Split(redirectURIs, ",") {
		if trimmed := strings.TrimSpace(redirectURI); trimmed != "" {
			opts.cfg.RedirectURIs = append(opts.cfg.RedirectURIs, trimmed)
		}
	}
	if err := opts.cfg.validate(); err != nil {
		return options{}, err
	}
	return opts, nil
}

func run(args []string, output io.Writer) error {
	opts, err := parseOptions(args, output)
	if err != nil {
		return err
	}
	if opts.healthcheck {
		return checkHealth(opts.cfg.IssuerURL)
	}
	logger := slog.New(slog.NewTextHandler(output, nil))
	issuer, err := newIssuer(opts.cfg, logger)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              opts.listen,
		Handler:           issuer.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	logger.Warn("serving a test OIDC issuer that signs anyone in; never expose it",
		"listen", opts.listen, "issuer", opts.cfg.IssuerURL, "client_id", opts.cfg.ClientID)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving: %w", err)
	}
	return nil
}

// checkHealth lets a container health check run the issuer binary itself,
// so the image needs no shell or HTTP client.
func checkHealth(issuerURL string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuerURL+"/.well-known/openid-configuration", nil)
	if err != nil {
		return fmt.Errorf("health check: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("health check: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check: discovery returned status %d", resp.StatusCode)
	}
	return nil
}
