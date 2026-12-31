# Desktop macOS release

## Bundle contents

Electron Builder packages these resources into `Gappd.app`:

- Go meeting engine: `build/gappd`;
- Swift capture app: `build/GappdCapture.app`;
- Swift Apple Speech app: `build/GappdSpeechTranscriber.app`;
- Swift diarizer: `build/gappd-diarizer`;
- diarization models and licenses from `gappd-diarizer/`;
- llama.cpp runtime from `desktop/resources/llamacpp/`.

Native runtimes and diarization models ship with the application. Managed setup downloads the selected llama.cpp meeting model and prepares the required Apple Speech asset.

## Release workflow

`.github/workflows/desktop-macos-release.yml` builds universal macOS releases on `macos-26`:

- pushes to `beta` create prerelease versions;
- manual runs publish an existing stable `vMAJOR.MINOR.PATCH` tag;
- Electron Builder emits DMG and updater ZIP targets;
- release verification checks the packaged app and expected artifacts;
- GitHub release publishing includes updater metadata and a generated release manifest.

The release workflow runs no tests. A manual stable run first needs the latest CI `test-and-build` check on the tagged commit to have passed (`.github/scripts/require-ci-success.sh`): it waits up to 15 minutes for a CI run that is still going, and stops before building if CI failed or never ran. CI runs on pushes to `main` and `beta` and on pull requests, not on tags, so tag a commit that is already on `beta`. When a test fails on a commit that passed elsewhere, fix the test; rerun it only to prove that it is flaky.

### Release notes

Before you tag a stable release, commit `desktop/release-notes/vMAJOR.MINOR.PATCH.md` on `beta`. Write it for people who use Gappd: what changed for them, in short `-` items, with no internal changes (CI, migrations, docs). The workflow checks out the tag and uses this file as the GitHub release body. Without the file, the body is a placeholder line. [getgappd.com/releases/](https://getgappd.com/releases/) shows the body of each stable release (markdown headings, `-` lists, paragraphs, `**bold**`, `` `code` ``, and `https` links) and shows "Fixes and improvements." for the placeholder. To fix the notes of a published release, edit the file and run `gh release edit <tag> --notes-file desktop/release-notes/<tag>.md`; the website shows the change within 10 minutes.

Workflow releases require all signing and notarization secrets. The workflow fails before building if any are absent, then imports the Developer ID certificate, enables hardened runtime, notarizes the app, and requires Gatekeeper verification.

The signing setup exports `CSC_KEYCHAIN` so Electron Builder uses the verified keychain. Do not also set `CSC_LINK`: that asks the builder to import the certificate again into a separate keychain.

Calendar-enabled releases also require the public `GAPPD_GOOGLE_OAUTH_CLIENT_ID` repository variable and the `GAPPD_GOOGLE_OAUTH_CLIENT_SECRET` repository secret, both from the Desktop client in the Gappd Production Google Cloud project. The build bakes both into the app, which exchanges and refreshes Google tokens directly with Google. Google requires the Desktop client secret at its token endpoint but does not treat it as confidential in an installed app.

Linear issues need the public `GAPPD_LINEAR_CLIENT_ID` repository variable; without it the build hides Linear. Create a public OAuth application at <https://linear.app/settings/api/applications/new> with the callback URL `http://localhost:47831/linear/callback`. Gappd signs in with PKCE and needs no client secret. For a development run, set the same variable in the environment.

Releases are signed by the Apple Developer team `7ZM2H3RN94` (Apple Account kristian_gosvig@hotmail.com); the certificate and the app-specific password are in NordPass. Builds up to 0.1.37 were signed by team `X95828B7PG`: macOS does not install an update signed by another team, so those installs do not update themselves, and their users download Gappd again once.

Required secrets:

- `APPLE_CERTIFICATE_P12_BASE64`
- `APPLE_CERTIFICATE_PASSWORD`
- `APPLE_SIGNING_IDENTITY`: the certificate name without the `Developer ID Application:` prefix, `kristian gosvig (7ZM2H3RN94)`; Electron Builder rejects the prefix
- `APPLE_ID`
- `APPLE_APP_SPECIFIC_PASSWORD`
- `APPLE_TEAM_ID`
- `GAPPD_GOOGLE_OAUTH_CLIENT_SECRET`

## Local packaging

From repository root:

```bash
npm run desktop:bootstrap
npm run desktop:dist:dir
```

Output lands under `desktop/release/`; renderer assets remain under `desktop/dist/`.

For one architecture, set the native build profile and pass the matching builder flags, for example `GAPPD_MAC_BUILD=x64 npm --prefix desktop run dist -- --mac dir --x64`. The release workflow uses `dist:mac:universal`.

Local packaging does not require Apple credentials. Release-only notarization and Gatekeeper checks are enabled through `GAPPD_ENABLE_NOTARIZATION=1` and `GAPPD_REQUIRE_GATEKEEPER=1`.
