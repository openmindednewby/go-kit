# go-kit

Shared Go building blocks for HTTP services: clock, tenant scope, JWT auth, RFC 9457 problem responses, Postgres pool and migrations, test kits (Postgres, Keycloak realm, token signer, log recorder), lifecycle runner and house lint analyzers.

Status: step 1 of the reference-service build. Layer, wrapper and mapping import rules are depguard rules in .golangci.yml; the one house analyzer left is lint/notags.

`make test` runs the unit tests (`-short` skips container tests); `make lint` needs the kit `.golangci.yml`.
