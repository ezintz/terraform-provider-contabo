# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

An OpenTofu provider for Contabo's API (servers, network, DNS, domains, object storage, users). It is
built and tested for OpenTofu 1.11 and later only: write `tofu` and "OpenTofu", never Terraform, in docs,
messages and examples (`just docs` fails when a generated page sends readers to Terraform).

The conventions for resources, names, secrets, commands, tests, commit messages and versions are in CONTRIBUTING.md, loaded here:

@CONTRIBUTING.md

## Commands

The tools come from `mise.toml` (`mise trust && mise install` once); `just docs` also needs python3. In a shell
without mise activated, write `mise x -- just test`. The provider tests exit without `tofu` on the PATH.

    go test ./internal/provider -run 'TestTagResource$' -count=1   # one test
    just test          # everything; about ten minutes, because the provider tests run one after another
    just lint
    just generate      # internal/contabo/*.gen.go, after api/corrections.go or api/oapi-codegen.yaml changed
    just coverage      # api/coverage.md, after a client call was added, removed or moved to another file
    just docs          # docs/, after a schema, a description or examples/ changed
    just install       # a local build for tofu to use; README.md has the dev_overrides block for ~/.tofurc
    just test-release  # release script checks, after a change to scripts/ or the release workflow
    just test-publish  # publish script checks, after a change to scripts/ or the release workflow

CI fails when `api.gen.go` or `docs/` differ from what `just generate` and `just docs` write. Never edit
`*.gen.go`, `docs/`, `api/coverage.md` or `internal/provider/testdata/uncovered.txt` by hand. A new object
needs its example in `examples/` (`resources/contabo_tag/` shows the files) before `just docs`.

The provider tests can be split over processes, since each has its own stand-in and its own temporary
`HOME`. This runs all of them in five to six minutes on 8 cores:

    (work=$(mktemp -d) && go test -c -o "$work/t" ./internal/provider && cd internal/provider || exit 1
    "$work/t" -test.list '.*' > "$work/all"
    for i in 0 1 2 3; do
      "$work/t" -test.run "^($(awk -v i=$i 'NR%4==i' "$work/all" | paste -sd'|' -))\$" > "$work/out.$i" 2>&1 &
    done; wait; tail -n 3 "$work"/out.*)    # each part must end in PASS

Do not use `t.Parallel()` instead: tests change process-wide state such as environment variables.

## How the pieces depend on each other

Contabo's API description drives everything:

1. `api/contabo-v1.yaml` is the description exactly as Contabo publishes it. Never edit it; `just update-api`
   replaces it.
2. `api/corrections.go` lists, by schema and field, where the real API was seen to answer differently.
   `api.Corrected()` applies the list and fails when a correction no longer fits, so that one Contabo has
   made itself gets deleted.
3. The corrected description is used twice: `just generate` writes the client from it, and
   `internal/fakeapi` checks every request and every answer against it during tests.
4. `TestEveryOperationIsUsed` parses the source of `internal/provider` for calls to `…WithResponse` methods
   and fails when an operation of the description is called by nothing. A new operation therefore needs a
   resource, data source or ephemeral resource, not an entry in `uncovered.txt`. `just coverage` writes that
   entry without complaint and the test then passes, so after running it check that `uncovered.txt` is still
   empty.

A wrong field in Contabo's answers is thus fixed in `corrections.go` followed by `just generate`, not by
special handling in a resource or in the stand-in.

`internal/contabo/client.go` wraps the generated client in a transport that logs in, sets the request and
trace ids, turns every answer that is not a 2xx into an `*APIError`, and repeats calls. After a gateway or
network error Contabo may already have acted, and a repeated `POST` could order a second server. So a `POST`
or `PATCH` is repeated only when Contabo refused it: on 429, and once after a 401 with a new login. A `PUT` is
not safe by its method either, because one of them installs a server again: after a gateway or network error
only the paths in `settingPut` are repeated. Keep these rules when touching retries, and add a path to
`settingPut` only when sending the call twice does no more than sending it once.

`day.go` and the `number` to `float64` mapping in `api/oapi-codegen.yaml` exist because the generator's
defaults failed on real data: a null cancel date broke the whole answer, and 32-bit floats rounded large ids
to other objects.

In `internal/fakeapi`, handlers run while `Server.mu` is held. A handler must not call the exported
`Add…`/`Remove…` methods, which take the same lock. A new area needs a state field and a `…Routes()` call in
`server.go`, and its `…Objects` function in `areas` in `internal/provider/provider.go`.

## The real API

Passing tests only show that the provider agrees with the description. When the real API behaves otherwise,
make the stand-in behave the same way, so that the tests cover it.

`go run ./internal/tools/livecheck` reads a real account and reports where the answers differ from the
corrected description. It refuses everything but `GET` and the login. It takes the credentials from
`CONTABO_*` or `~/.cntb.yaml`, and so does the provider itself: a `tofu apply` outside the tests can act on
the real account, where creating a server, object storage, private network or domain places a paid order.

README.md says which objects have been tried on the real API. Update that when it changes.

A release starts from the signed tag made by `scripts/sign-release` after the release
pull request was merged; only the maintainer runs it. `release-notes/<tag>.md` has to be
on `main` before that merge. The job that builds cannot sign, and the job that holds the
GPG key runs no code of this project — keep it so. `.github/workflows/build.yml` must keep
its name because attestations contain its path.
