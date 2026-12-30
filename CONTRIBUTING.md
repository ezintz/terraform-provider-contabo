# Adding to the provider

The aim is that every operation of Contabo's API is reachable from OpenTofu. This
page says how an object is added so that the next one looks like the last.
`contabo_tag` is the plain example to copy; `contabo_secret` shows a value that
must stay out of the state file; `area_audits.go` shows many alike objects built
from one table.

## Where things go

The API is divided into areas (tags, secrets, instances, images, network, dns,
storage, accounts, domains, troubleshooting). An area owns:

- `internal/provider/area_<area>.go`: the list of its resources, data sources and
  ephemeral resources. Nothing is in the provider until it is named there.
- `internal/provider/<object>.go`: the model of one object as OpenTofu stores it,
  the function that fills it from Contabo's answer, and the call that reads it.
- `internal/provider/<object>_resource.go`, `<object>_data_source.go`,
  `<object>_ephemeral.go` and `<object>_test.go`.
- `internal/fakeapi/<area>.go`: the area's part of the stand-in for Contabo that
  the tests run against, with its state and its routes.

Helpers that only one area needs stay in that area's files. `common.go`,
`provider.go` and `fakeapi/server.go` are shared; change them only for something
every area gains from.

## Names

- A resource is `contabo_<object>`. The data source for one object has the same
  name and takes the id; the data source for many is the plural
  (`contabo_tags`) and holds them in an attribute of that plural name.
- Attributes are Contabo's field names in snake case (`displayName` becomes
  `display_name`). `id` is Contabo's own identifier in its own type: a number
  where Contabo uses a number, text where it uses text.
- Times are text as Contabo sends them.

## Resources

- **Create** saves the id into the state as soon as Contabo has given one, then
  reads the object back. A failure of the read then leaves an object OpenTofu
  knows about, not an orphan that may cost money.
- **Update** sends the change and reads the object back.
- **Read** removes the resource from the state when Contabo answers 404
  (`contabo.IsNotFound`), so that OpenTofu plans to create it again.
- **Delete** treats 404 as done.
- **Import** is by id. An object that only exists inside another is imported as
  `<outer id>/<inner id>`. The error for a malformed id shows a working example.
- An optional attribute that Contabo fills in when it is left out is
  `Optional` and `Computed`. A computed attribute that never changes by itself
  gets `UseStateForUnknown`, so that plans do not show it as "known after apply".
- An attribute Contabo cannot change after creation gets `RequiresReplace`, and
  its description says so.
- What Contabo's description limits (lengths, patterns, allowed values) is checked
  by a validator, so that a mistake is reported at `tofu validate` and not by a
  refused call.
- Every schema and every attribute has a `MarkdownDescription` in plain words. It
  is the documentation. Say what a unit is, what a value means, and what costs
  money or destroys data.

### What costs money or cannot be undone

Contabo cannot delete a server, an object storage or a domain; it can only cancel
them to the end of the term. Destroying such a resource cancels it. Its
description says that creating it places an order and that destroying it cancels.

### Secret values

Anything secret is `Sensitive`. A secret that Contabo never returns is offered
twice, as `contabo_secret` does: `x`, stored in the state, and `x_wo`, write-only
and never stored, with `x_wo_version` to say when a new value is to be sent.
Exactly one of the two may be set.

### Calls that are commands

Not every call creates, changes or deletes an object.

- A command that leaves the object in a state that can be read back is an
  attribute of the object's resource: a server is started or stopped by setting
  `power_state`, not by a resource called "start".
- A command that leaves nothing to read back (restart, send an e-mail again) is a
  small resource named after it, with a `triggers` map of text. It runs when the
  resource is created; changing `triggers` replaces the resource and so runs the
  command again; destroying it does nothing.
- A call that only returns a short-lived secret (a single sign-on token) is an
  ephemeral resource, so that the secret reaches neither plan nor state. An
  ephemeral resource is opened on every plan and every apply, so this fits only
  a call that changes nothing at Contabo. Asking for a domain's auth code
  generates a new one, which is why that is a resource with `triggers`.
- A call that only answers a question is a data source.

### Waiting

When Contabo answers before the work is done (installing a server, downloading an
image), the resource waits with `waitFor` from `common.go` until the state it
promised is reached, and takes its limit from a `timeouts` block
(`terraform-plugin-framework-timeouts`).

## Calling Contabo

- Every method of the client returns an error for any answer that is not a 2xx, so
  a caller checks `err` and nothing else. Report it with
  `apiFailure(&resp.Diagnostics, "create the tag", err)`; the text completes
  "Could not …".
- Contabo wraps even a single object in a list under `data`; `one` unwraps it and
  fails cleanly when the list is empty.
- `made` does the same for the answer to a change. There a missing object does not
  mean that nothing happened, and the error says so. Where Contabo does not report
  what was changed, check `astray` too, or a page sent by something in between
  would count as Contabo's word.
- A list call goes through `contabo.All`, which walks all pages. Never read only
  the first page.
- Leave `XRequestId` empty in the parameters; the client fills it in. Set it only
  where the call has to be found again in an audit log, as `instance_reinstall.go`
  does.

## Tests

[mise](https://mise.jdx.dev) installs the tools at the versions in `mise.toml`, which CI uses too: run
`mise trust && mise install` once. If your shell does not activate mise, write `mise x -- just test`.
After changing a version there, run `mise lock`. No test may call Contabo.

Each test starts a stand-in with `fakeapi.New(t)` and runs real configurations
against it through the installed `tofu`. The stand-in checks every request it
receives and every answer it gives against Contabo's API description and fails
the test on a mismatch. Do not work around such a failure: either the provider
sends something the description does not allow, or the stand-in answers with
something it does not promise. Where the description itself is plainly wrong,
say so in a comment at that place.

An area's part of the stand-in has:

- its state in a struct that is one field of `Server`, filled in its `…Routes`
  function;
- one handler per operation, registered on `s.mux` by method and path;
- `Add…` and `Remove…` methods for tests to put an object in place or delete it
  behind the provider's back, and a reader for anything a test cannot see in the
  state.

It does not look into another area's state: where an operation names an object of
another area (a server a firewall is put on), any id is accepted.

The migration guide (`templates/guides/migration.md.tmpl`) shows the files in
`examples/migration/`, and a test takes the steps of the guide with those files. A
wrong step there can cost a reader a server, so a step that no test takes does not
go into the guide. `just test-migration` begins with Contabo's own provider.

A resource's tests cover at least: create with every attribute checked, import,
a change in place (checking that the id stayed the same), a change that replaces,
re-creation after the object was deleted outside, and a wrong value rejected
before any call is made. A list data source is tested with
`fake.MaxPageSize = 2` and more objects than fit on a page.

A resource also needs an entry in `resourceConfigs` (`resource_configs_test.go`)
that sets every argument it has. `just test-upgrade` creates each of them with the
released version of the provider and then plans with this code. The plan has to be
empty and the state unchanged; anything else is what users would see after
raising the version. An argument with a default is also left out of one entry, and
an argument whose change makes a new object is changed in `planChanges`.

## Commit messages

Commit messages and titles of pull requests follow
[Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/):
`<type>(<area>): <what the change does>`, for example
`fix(network): leave out the rule Contabo adds to every firewall`. After the colon comes a
plain imperative sentence that begins in lower case and has no full stop. The area is one
of those listed under "Where things go" and is left out when the change is not about one.

- `feat` and `fix` are for what users of the provider notice: something new, or something
  that was wrong.
- Everything else is `docs`, `test`, `refactor`, `perf`, `build` (the Justfile, the
  generated client, dependencies), `ci` or `chore`.
- A change that breaks a configuration or a state that worked has `!` before the colon and
  a last paragraph `BREAKING CHANGE: …` that says what users have to do.

The body says why, what was seen, and what was tested with which result.

## Version numbers

Versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html), and the tag is
the version with a `v` in front. What the promise covers is what users write or keep: the
names and meaning of resources, data sources, arguments and attributes, the ids for an
import, the state, the settings of the provider with their environment variables, and the
oldest OpenTofu version that works.

| The release has | before 1.0.0 | from 1.0.0 on |
| --- | --- | --- |
| a breaking change | 0.**x**.0 | **x**.0.0 |
| a `feat` | 0.**x**.0 | 1.**x**.0 |
| only a `fix` or a `perf` | 0.2.**x** | 1.0.**x** |

The highest row that applies decides. The other types need no release of their own, except
when an updated dependency closes a vulnerability in the plugin: that counts as a `fix`.

## A release

Release Please reads the commits on `main`, so pull request titles and commit messages
decide the version. Merge pull requests with "Rebase and merge", which gives the
commits a new date. Release Please takes the commits in the order of their dates, so
with a merge commit a change that was committed before the last release and merged after
it would be left out, even a breaking one. Only the maintainer releases:

1. Release Please keeps a pull request open with the next version and `CHANGELOG.md`.
2. Write `release-notes/<tag>.md` for that version and merge it to `main` in its own pull
   request. Never put it into the release pull request, which may change only the
   changelog and the version. A version merged without notes is lost, because its tag has
   to be on that commit.
3. Select "Approve workflows to run" on the release pull request, because GitHub does not
   start checks for its own bot, and merge it only when they are green. Nothing blocks the
   merge otherwise.
4. Run `scripts/sign-release` from an up-to-date `main`. It checks the settings of the
   repository, shows the version and commit, signs the tag with the SSH release key and
   pushes it. CI refuses a tag made in any other way, but a tag on a commit from before
   this workflow would start the old one, which does not check, so never tag by hand.
5. The workflow "Release" runs all of CI, builds a draft, attests the files, signs the
   checksum file with the GPG key, verifies everything and publishes it last. If it fails,
   repeat the failed jobs; a published version is never built again.

`scripts/sign-release` refuses until the repository is set up for this: immutable
releases are on, a rule lets only administrators create `v*` tags, another one forbids
everybody to change or delete them, and the variable `RELEASE_SIGNING_KEY` holds the
public key, which is also a signing key of the maintainer on GitHub. It also refuses
when the environment `release` is open to anything but `v*` tags or when a `GPG_`
secret exists in the repository itself. GitHub Actions must
also be allowed to create pull requests.

The environment `release`, which only `v*` tags can use, holds `GPG_PRIVATE_KEY` and
`GPG_PASSPHRASE`. Neither may exist as a secret of the repository too, because a workflow
on any branch could read it there. `scripts/release-key.asc` is the public GPG key the
OpenTofu registry has. When the key changes, change both.

**Giving up a version.** A pushed tag cannot be moved or deleted. Cancel its run if one
is still active and wait until it has stopped. Then replace the label
`autorelease: pending` of its merged pull request with `autorelease: tagged`, delete the
draft release if there is one, and merge the fix. Release Please then proposes the next
version. If the version never got a tag (merged without notes), Release Please does not
find where it ended and would count all old commits again. Then the pull request with
the fix also sets `last-release-sha` in `release-please-config.json` to the commit of
the merged release pull request, and it is removed again after the next release, because
it overrides the normal search.

The text of a release is `release-notes/<tag>.md`, for example `release-notes/v0.2.0.md`:

- Write for somebody who uses the provider. Begin with what they have to do or to know
  before raising the version, then say what is new and what is fixed, with the number of
  the pull request.
- Say what was checked against the real API and what was not, and keep it in agreement
  with the note at the top of README.md.
- Put each paragraph and each list item on one line. GitHub shows a line break in the text
  of a release as one.
- Link files with their full address at the tag
  (`https://github.com/ezintz/terraform-provider-contabo/blob/v0.2.0/…`). A relative link
  leads nowhere from a release.

The job `release-dry-run` builds the release of the newest notes in `release-notes/` on
every pull request, without publishing it.

`tofu init` finds a new version only about 45 minutes after its tag is pushed. The
OpenTofu registry looks for new tags every 15 minutes, and the release workflow runs all
of CI before it publishes, which takes about as long. So the registry usually sees the tag
before the release has files, records an error and leaves the version alone for 30 minutes.
A look after that finds the files and lists the version. Nothing has to be done but wait:
tagging or releasing again does not make it faster, and a second error would double the
pause to an hour. Asking too early can even make it slower: the registry's web server
keeps the answer "not found" for a download for 20 minutes, also after the version is
listed. (`filterNewReleases` in `src/internal/provider/build.go` of `opentofu/registry`;
both seen with v0.2.0.)

After the release, set `upgrade_from` in the Justfile to the new version.
`just test-upgrade` builds that version from its git tag.

`comparison/` holds the comparison with Contabo's own provider at the versions it names.
It is not brought up to date with each release.

## Before a commit

    just test
    just test-upgrade  # after a change to a resource; needs the git tag of the released version
    just test-release  # after a change to scripts/ or the release workflow
    just test-publish  # after a change to scripts/ or the release workflow
    just lint
    just vuln        # after a change to go.mod
    just coverage    # rewrites api/coverage.md and the list of unused operations

Comments say what the code cannot: why something is done, or what Contabo does
that one would not guess. They do not repeat names or signatures. Words are plain
and for someone who runs servers, not for someone who knows this code.
