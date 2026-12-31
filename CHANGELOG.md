# Changelog

All notable changes to this fork are documented here. This fork is based on
`SierraJC/terraform-provider-coolify` with `coolify_application` resource added
from PR #87 plus subsequent fixes.

## v1.3.0 (2026-12-31)

### Added
- **Coolify behind Cloudflare Access.** New optional, sensitive provider attributes `access_client_id` and
  `access_client_secret` (environment: `COOLIFY_ACCESS_CLIENT_ID`, `COOLIFY_ACCESS_CLIENT_SECRET`) send the service
  token headers `CF-Access-Client-Id` and `CF-Access-Client-Secret` with every request, retries included. Both or
  neither must be set, the endpoint must be https, and the headers go to the endpoint's scheme, host and port only.

### Changed
- **Redirects are no longer followed.** The Coolify API does not redirect. An endpoint that only worked through a
  redirect (for example `http://` where the server moves to `https://`) now fails with the target in the message: set
  `endpoint` to it.
- **An HTML page instead of an API answer is an error that names Cloudflare Access.** This includes a 404 page: it no
  longer counts as "the resource is gone".
- **The API token and the Access token are masked in error bodies** that diagnostics print.

## v1.2.8 (2026-12-03)

### Fixed
- **`coolify_service` update no longer fails with "Provider produced inconsistent result after apply".** Coolify
  stores an empty description as null (Laravel turns `""` into null), so GET returns none. A service whose state or
  plan held `description = ""` read back null and the apply errored (`.description: was cty.StringVal(""), but now
  null`). The read now keeps `""` where the plan or state holds it and the API returns none; a value from the API
  still wins. Hit bumping the lab TeamSpeak image. The change had reached Coolify, only the state write complained.

## v1.2.7 (2026-11-10)

### Fixed
- **No endless diff for omitted Optional+Computed fields that Coolify leaves null.** The plan modifier marked an
  omitted field Unknown whenever its prior state was null, on updates too, so `custom_network_aliases` (null in
  Coolify for every app) showed `+ (known after apply)` on every plan. It now keeps the prior state, null included,
  when the resource exists; Unknown stays for creates only. Applies to all 19 fields that use the modifier.
- **`git_repository` refreshes when the repository really changed.** `preserveGitRepository` kept the state value for
  any difference, so a stale repository in state never refreshed (kreeva-web's app kept reading
  `wappsdev/vaulter-web`). It now keeps the state value only when it names the same repository in another form (URL
  vs `owner/repo`).

## v1.2.6 (2026-11-10)

### Fixed
- **Docker Image apps can be updated.** `coolify_application` sent the read-back `build_pack` in every update, and a
  Docker Image app reads back `"dockerimage"`, which Coolify's `PATCH /applications/{uuid}` rejects with 422 "The
  selected build pack is invalid" (it accepts only `nixpacks`, `static`, `dockerfile`, `dockercompose`). The update
  body now carries `build_pack` only when it is one of those. Hit adopting royco's GHCR image apps in the lab project.

## v1.2.5 (2026-10-01)

### Fixed
- **Start/stop/restart calls use POST.** Coolify v4.3.23 moved
  `/{applications,databases,services}/{uuid}/{start,stop,restart}` from GET to POST and
  answers GET with 405 ("This endpoint has changed to a POST request."). This broke
  `coolify_service` updates with `instant_deploy = true` and the database resources'
  post-update restart. Only these nine request builders changed in `api_gen.go`; the
  vendored `tools/openapi.yml` was updated to match.
- **`coolify_service` update no longer sends `destination_uuid`.** Coolify's
  `PATCH /services/{uuid}` rejects it with 422 "This field is not allowed" (create-only,
  like server/project/environment). Any in-place update of a service that set
  `destination_uuid` failed. Hit bumping the lab TeamSpeak image.

## v1.2.4 (2026-09-14)

### Fixed
- **`coolify_service` create no longer taints the resource** with "Provider returned
  invalid result object after apply". `environment_uuid` and `destination_uuid` are
  Optional+Computed but Coolify's GET never returns them; left unset in config they were
  Unknown at create and copied verbatim into the post-apply state. They now resolve to
  null when Unknown (configured values are kept). Hit creating the lab TeamSpeak service.

## v1.2.3 (2026-05-29)

### Added
- **`coolify_application.custom_network_aliases`** (Optional+Computed string). Docker
  network alias(es) for the container — the field Coolify already returns on GET but
  the provider didn't model (forcing a `null_resource` + raw API PATCH downstream,
  e.g. vaulter's `vaulter-<svc>` aliases). Wired through create (all 5 source types),
  update, and read. **Sent on update** (unlike `custom_labels`, Coolify does not
  auto-normalize it). `UseStateForUnknownUnlessNull` modifier (preserve on update,
  Unknown on create). Lets vaulter fold its 19 alias null_resources into the resource.

## v1.2.2 (2026-05-29)

### Fixed
- **`coolify_application` Update rejects `github_app_uuid`.** Coolify v4 returns
  422 `{"github_app_uuid":["This field is not allowed."]}` on update — the GitHub
  App association is create-only (same class as project/server/environment/
  destination, already omitted). `ToAPIUpdate` still included it, so importing an
  app with `github_app_uuid` set 422'd on the first apply. Removed it from the
  update payload. Surfaced during the vaulter Spec 3 import.
- **`useStateForUnknownUnlessNull` left omitted Optional+Computed fields Unknown
  on update.** When an attribute was absent from config (ConfigValue null) and the
  framework marked PlanValue Unknown (the common case on update), the modifier's
  early `if !PlanValue.IsNull() { return }` skipped pinning to prior state →
  the value stayed Unknown after apply → `Provider returned invalid result object
  after apply`. This only triggered when *another* field forced an update (e.g.
  `source_type` set in config while read returns null) and `custom_labels` was
  omitted. Fixed all three variants (String/Int64/Bool) to pin prior state on
  update and only mark Unknown on create. Apps that set these fields (lab/vibe-pro)
  are unaffected — they return early at the config-set guard. Surfaced during the
  vaulter Spec 3 import.

## v1.2.1 (2026-05-29)

### Fixed
- **`coolify_service` Update rejects create-only identity fields.** Coolify v4
  service update endpoint returns 422 `{"environment_name":["This field is not
  allowed."],...}` for `environment_name`, `environment_uuid`, `project_uuid`,
  `server_uuid` — they are create-only, identical behavior to
  `coolify_application` (fixed in v1.0.1). The generated `UpdateServiceByUuidJSONBody`
  struct had these as required `string` (no omitempty), so they always
  serialized — even as empty string — and got rejected. Changed the four fields
  to `*string` + `,omitempty` in `api_gen.go` and removed them from
  `ToAPIUpdate`. Discovered during vibe-nats adoption smoke test.

## v1.2.0 (2026-05-29)

### Added
- `coolify_service` resource: `connect_to_docker_network` field exposed
  (Coolify Update API accepts it; previously absent from schema).
- `ValidateCreatePlan` helper: enforces that `compose` is non-empty AND at
  least one of `environment_name`/`environment_uuid` is set. Catches
  Coolify 422 client-side with a clear attribute-level error.

### Changed
- `coolify_service`: applied Spec 2 plan modifier lessons (v1.1.6 cohort).
  `description`, `name`, `destination_uuid`, `environment_uuid` now use
  `stringplanmodifier.UseStateForUnknown()` to prevent perpetual drift on
  Optional+Computed fields. `destination_uuid` Default `""` removed (was
  injecting empty string into state).
- `coolify_service`: `environment_uuid` is now Computed (Coolify Read
  returns it).

### Breaking changes
- `coolify_service` Import format changed from
  `<server_uuid>/<project_uuid>/<environment_name>/<service_uuid>` to
  single UUID (`<service_uuid>`), consistent with `coolify_application`.
  No known production consumers at the time of this release.

## v1.1.6 (2026-05-28)

### Fixed
- **`description` modifier upgrade.** v1.1.5 added `UseStateForUnknownUnlessNullString`
  but its existing `!PlanValue.IsNull()` early-return is wrong for Optional+Computed
  fields where PlanValue starts as Unknown (not null). Replaced with the standard
  `stringplanmodifier.UseStateForUnknown()` from the framework, which properly
  preserves state when plan is Unknown. Already used by `git_commit_sha` etc.

## v1.1.5 (2026-05-28)

### Fixed
- **`description` perpetual drift.** Field was `Optional + Computed` without a
  PlanModifier, so when HCL leaves it null but Coolify GET returns a value,
  every plan computes `description = (known after apply)` and shows a
  spurious update. Added `UseStateForUnknownUnlessNullString` modifier
  (same pattern used by `custom_labels`, `git_commit_sha`, etc.) so the
  state value is preserved when HCL is null.

## v1.1.4 (2026-05-28)

### Fixed
- **`semanticEqual` now filters Coolify's `redirect-to-https` middleware line.**
  v1.1.0 only filtered `tls.certresolver=letsencrypt`. Coolify v4 also injects
  `traefik.http.routers.<name>.middlewares=redirect-to-https` on the HTTP
  router of any HTTPS-enabled app. Without filtering, Read refresh sees
  state and Coolify diverge by this line, plan modifier fails to suppress
  the diff, and `tofu plan` shows a perpetual update for apps that haven't
  changed. Adding this rule to `filterCertResolver` makes the comparison
  ignore the auto-injection.

## v1.1.3 (2026-05-28)

### Fixed
- **Update flow: force `custom_labels` to plan value in post-apply state.**
  Even with the v1.1.0 semantic-equality modifier + v1.1.2 `preserveCustomLabels`
  helper, Coolify v4 adds runtime-context lines beyond `tls.certresolver`
  (e.g. `traefik.http.routers.<name>.middlewares=redirect-to-https` on HTTPS
  apps). These rules are too varied to enumerate in the normalize filter, and
  attempting to does not survive future Coolify changes. Update now overrides
  `data.CustomLabels = plan.CustomLabels` after `ReadFromAPI`, so Terraform's
  consistency check passes regardless of Coolify mutation. The Read path
  still uses `preserveCustomLabels` (semantic equality OR explicit user
  change via Coolify UI both flow through normally).

## v1.1.2 (2026-05-28)

### Fixed
- **`docker_compose_raw` rejected on Update for non-dockercompose source types.**
  Coolify v4 GET returns `docker_compose_raw` content for any app whose
  `build_pack=dockercompose`, but Update PATCH rejects it with 422 unless
  `source_type=dockercompose`. New helper `conditionalDockerComposeRaw` omits
  the field from the payload for all other source types. Unblocks adoption of
  `private-github-app` apps that use `build_pack=dockercompose` (the YAML
  comes from `docker_compose_location` in the git repo, not raw content).
- **`custom_labels` "produced inconsistent result after apply" error.**
  After Update, Coolify returns server-mutated labels (base64↔plaintext +
  letsencrypt certresolver injection). The provider previously stored these
  in the post-apply state, but Terraform's consistency check compares state
  to plan and raises a hard error on any difference. New helper
  `preserveCustomLabels` keeps the plan value in state if the API value is
  semantically equal (via the v1.1.0 modifier's normalize logic). Genuine
  user changes via Coolify UI still flow through (semantic-different →
  state updated → next plan shows diff).

## v1.1.1 (2026-05-28)

### Fixed
- `ToAPIUpdate` now uses `expand.StringOrNil` for all string fields instead of
  `expand.String`. Coolify v4's GET endpoint returns empty strings (`""`) for
  source-type-incompatible fields (e.g., `docker_compose_raw=""` on a
  `private-github-app` + dockerfile app). The provider previously preserved
  these empty strings in state and sent them back on Update, triggering
  Coolify validation errors like `{"docker_compose_raw":["This field is not
  allowed."]}` (Laravel rejects the field even with `omitempty` on the JSON
  tag — `omitempty` only skips nil pointers, not pointer-to-empty-string).
  StringOrNil collapses `""` → nil, letting omitempty drop the field from
  the payload. Unblocks Tofu adoption of all source-type variants.

### Behavior change
- HCL `field = ""` (empty string) is now equivalent to `field = null` on
  update — the field is omitted from the API payload, preserving Coolify's
  current value. To explicitly clear a value on Coolify, omit the attribute
  from HCL or set it to `null`. Empty-string-as-clear is no longer supported
  (it never worked correctly anyway due to the above bug).

## v1.1.0 (2026-05-28)

### Added
- `CoolifyLabelsSemanticEqual` plan modifier on `custom_labels`. Recognizes
  Coolify v4's server-side label normalization (base64↔plaintext re-encoding +
  automatic `tls.certresolver=letsencrypt` injection on Traefik routers) as
  semantic no-op. Prevents drift loops; enables safe Tofu adoption of existing
  Coolify applications with file-based TLS setups (e.g., CF Origin Cert via
  Traefik dynamic config).
- Unit test coverage for normalization algorithm (12 table-driven cases +
  isolated helper tests).

### Notes
- `ToAPIUpdate` continues to omit `custom_labels` (carried over from v1.0.3) —
  defensive, avoids unnecessary server-side mutation when only other fields
  change.
- Backward-compatible: no schema breakage. Downgrade NOT supported (state
  written by v1.1.0 remains compatible, but v1.0.x will resume showing drift).

## v1.0.3 (2026-05-28)

### Fixed
- Omit `custom_labels` from `UpdateApplicationByUuidJSONRequestBody`. Coolify
  v4 mutates labels on update; sending them explicitly previously overwrote
  user intent. (Mitigation attempt — Coolify still mutates server-side even
  with payload omission; full fix arrives in v1.1.0.)

## v1.0.2 (2026-05-28)

### Fixed
- Omit `destination_uuid` from update payload (create-only on Coolify API).
- Remove `Computed: true` flag from `destination_uuid` schema (API does not
  return it on read, breaks consistency).

## v1.0.1 (2026-05-28)

### Fixed
- Omit `project_uuid`, `server_uuid`, `environment_name` from update payload.
  These fields are create-only on Coolify v4 and return HTTP 422 when sent in
  an update body.

## v1.0.0 (2026-05-28)

### Added
- `coolify_application` resource (CRUD + import + 6 source types) from
  PR #87 by FaureAlexis against upstream SierraJC/terraform-provider-coolify.
- Fork distribution under registry.wapps.co with GPG-signed releases.
