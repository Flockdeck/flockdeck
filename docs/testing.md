# Testing

Every package with tests has a `TestMain` that keeps it off the real config
directory, the stored API keys and the real network:

```go
func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }
```

`internal/store`'s own tests use `internal/testiso/iso` directly, because
`testiso` imports `store`.

- No test uses a real state directory. The IDE's is `flockdeck-ide` under the
  user's config directory; `internal/testiso` redirects and guards it.
- No test runs its own test binary again without a depth guard
  (`internal/testiso/depth`). A package that fakes `claude` for a test builds it
  as a separate program that cannot start itself.
- Tests talk to loopback only.
- Test package binaries must differ in their first 15 characters
  (`internal/testiso/depth` checks this).

Run the packages you touched:

```sh
go test ./ide/internal/files
cd ide/web && npm run typecheck && npm test
```

The client's tests run in Node with no browser and no network.
