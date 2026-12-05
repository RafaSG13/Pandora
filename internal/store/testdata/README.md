# Format fixtures

Files written once, by the code of the time, and checked in. The tests in
`fixtures_test.go` (store) and `internal/cli/fixtures_test.go` load every one
with the current code, so a change that stops an older file from opening fails
CI. All data is synthetic.

**Never regenerate or edit a fixture.** A rewritten fixture proves nothing. A
new format version or field gets new files next to the old ones. The generators
(`gen_fixtures_test.go`, build tag `fixturegen`) refuse to overwrite a file:

```sh
go test -tags fixturegen -run TestGenerateFixtures ./internal/store
go test -tags fixturegen -run TestGenerateExportFixtures ./internal/cli
```

| File | What it is |
| ---- | ---------- |
| `vault-v3-plain.json` | v3 vault, cheap Argon2 cost: tags, history, multi-line, unicode and 32 KB values, empty value and category |
| `vault-v3-defaultkdf.json` | v3 vault with the production Argon2 cost (64 MiB, 3 passes) |
| `vault-v3-sharing.json` | v3 vault with a share identity and the peer `sender` |
| `share-v1.age`, `share-v1.payload.json` | a `pandora-share` v1 file sealed for the sharing vault, and its payload |
| `vault-v2-refused.json` | a version 2 vault (Pandora 0.7 or earlier): must be refused and never modified |
| `*.expected.json` | what each vault must contain; the password is `fixture correct horse` |

The export files are in `internal/cli/testdata`: `export-v1-plain.json`,
`export-v1-values.age` (passphrase `fixture export passphrase`, written with
current code) and `export-0.7.0.age` (written by Pandora 0.7.0 itself,
passphrase `fixture passphrase`). The vault fixtures were also written with
current code, not by released binaries.
