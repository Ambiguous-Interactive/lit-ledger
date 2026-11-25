# Session 240 — Search EPUBs with strict OpenSearch clients

The GitHub connector confirmed the checkout matched main at `dea56c9`
and [CI Success passed](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45497074446/job/138813333275).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Web already uses React and React DOM 19.3.1,
mobile pins 19.3.0, and the root and web use TypeScript 6.0.3.
The grouped update remains open with
[CI Success failing](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).

With `OPDS_PUBLIC_ORIGIN` configured, Reading devices gives readers the
public catalog URL to use for setup. The OpenSearch description advertises
that same URL for title search, including when TLS terminates at a proxy.
The origin comes from deployment configuration. The catalog, search,
pagination, and download still require the device's library credential.
With the setting empty, KOReader resolves the relative template and the
web page displays the browser's catalog URL.

```bash
GOTOOLCHAIN=auto go test -race -tags fts5 ./internal/api ./internal/config \
  -run 'Test(OPDSScopedEPUBAcquisition|LoadOPDSPublicOrigin)' -count=1
npm run test --workspace web -- src/pages/__tests__/ReadingDevices.test.tsx
```

Before the changes, the strict parser rejected the relative template for
both direct HTTP and TLS-proxied catalog addresses. Configuration tests also
showed that an unusable host could be accepted, and the Reading devices test
showed that setup displayed the browser's address even when the API supplied
the configured URL. After the changes, the configured origin is validated
at startup, the UI displays it, and the strict parser accepts the template.
The API test follows query pagination and verifies that forwarded values
do not change the destination.

A local smoke run used the OPDS browser from the official KOReader
v2026.07.1 Linux ARM64 build with a direct HTTP server and with an HTTPS
reverse proxy forwarding to an HTTP backend. It discovered search,
matched a query containing `%2F! 界`, followed 50 results and one more on
the second page, and downloaded the matching EPUB byte for byte. It also
passed with the default relative template. A strict client built with Go's
HTTP and XML parsers refused relative search templates and followed the
50+1 authenticated results in both configured deployments. The proxy
rewrote the backend host and sent forwarding headers that disagreed with
the public address.

The OpenSearch grammar includes a scheme and authority. Using the
operator-supplied origin keeps the generated template independent of
request headers and preserves the public scheme and port.
[OpenSearch 1.1 template grammar](https://github.com/dewitt/opensearch/blob/master/opensearch-1-1-draft-6.md#template-grammar) ·
[OPDS 1.2 Search](https://specs.opds.io/opds-1.2.html#3-search)

Hosted review reproduced numeric host spellings that can resolve differently
across clients. Configuration tests first accepted those values. Startup now
rejects them and accepts standard IPv4 and IPv6 literals.
[Numeric hostname follow-up #234](https://github.com/Ambiguous-Interactive/lit-ledger/issues/234) ·
[URL Standard host parsing](https://url.spec.whatwg.org/#host-parsing)

Cross-device reading progress and its edition and replay cases remain open
in [#188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188).
