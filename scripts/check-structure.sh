#!/usr/bin/env bash
# Checks the agreed repository layout, that docs/general-rules.md is still unchanged, that every
# tracked shell script is executable in git, that no internal/personal data is leaked
# (scripts/check-public-safe.sh), and that the extension's theme equals the web app's (needs node).
# Run from anywhere: ./scripts/check-structure.sh. Used by CI (Structure job).
set -euo pipefail
cd "$(dirname "$0")/.."

# sha256 of docs/general-rules.md. Keep this file untouched; put project-specific rules in CLAUDE.md.
readonly GENERAL_RULES_SHA256=1aa0add8a72de919405d27efccf932a6f91934c487f716091577ed1d1a8b6caa

required=(
  README.md
  LICENSE
  CLAUDE.md
  .gitignore
  .gitattributes
  .claude/settings.json
  docs/general-rules.md
  docs/decisions/README.md
  docs/design.md
  scripts/check-public-safe.sh
  .github/workflows/ci.yml
  # Each session adds the paths its slice creates, in its own block below, in the same commit.
  # -- backend and api --
  service/api/openapi.yaml
  service/api/redocly.yaml
  service/api/error-catalogue.json
  service/backend/README.md
  service/backend/go.mod
  service/backend/go.sum
  service/backend/Dockerfile
  service/backend/.dockerignore
  service/backend/.golangci.yml
  service/backend/config/config.yml
  service/backend/config/config.local.yml
  service/backend/config/config.test.yml
  service/backend/cmd/server/main.go
  service/backend/internal/app/app.go
  service/backend/internal/boundaries_test.go
  service/backend/internal/infra/audit/audit.go
  service/backend/internal/infra/auth/jwt_service.go
  service/backend/internal/infra/configuration/secret_sources.go
  service/backend/internal/infra/database/migrate.go
  service/backend/internal/infra/hosting/routers.go
  service/backend/internal/infra/notifications/notifications.go
  service/backend/internal/infra/oidclogin/login.go
  service/backend/internal/platform/apierrors/catalogue.go
  service/backend/internal/platform/apispec/openapi.yaml
  service/backend/internal/platform/permissions/permissions.go
  service/backend/internal/system/system.go
  service/backend/internal/modules/identity/module.go
  service/backend/internal/modules/candidate/module.go
  service/backend/internal/modules/jobs/module.go
  service/backend/internal/modules/tailoring/module.go
  service/backend/internal/modules/autofill/module.go
  service/backend/scripts/fetch-deps.sh
  service/backend/scripts/test.sh
  service/backend/scripts/lint.sh
  service/backend/scripts/lint-spec.sh
  service/backend/scripts/vendor.sh
  service/backend/scripts/build-image.sh

  # -- ai platform --
  service/backend/internal/platform/ai/ai.go
  service/backend/internal/platform/ai/module.go
  service/backend/internal/platform/ai/aitest/fake.go

  # -- main CV, application profile, rendering (slice-cv) --
  service/backend/internal/platform/cvdoc/document.go
  service/backend/internal/platform/cvdoc/render.go
  service/backend/internal/platform/cvdoc/docx.go
  service/backend/internal/platform/cvdoc/pdf.go
  service/backend/internal/platform/cvdoc/palette.go
  service/backend/internal/platform/cvdoc/sample.en.json
  service/backend/internal/platform/cvdoc/messages/en.json
  service/backend/internal/platform/cvdoc/messages/hu.json
  service/backend/internal/platform/cvdoc/messages/de.json
  service/backend/internal/platform/cvdoc/templates/cv.html.tmpl
  service/backend/internal/platform/cvdoc/fonts/source-sans-3/OFL.txt
  service/backend/internal/platform/cvdoc/fonts/source-serif-4/OFL.txt
  service/backend/internal/platform/contracts/candidate.go
  service/backend/internal/platform/money/money.go
  service/backend/internal/modules/candidate/api/api.gen.go
  service/backend/internal/modules/candidate/migrations/00002_cv_and_profile.sql
  service/frontend/src/features/cv/manifest.ts
  service/frontend/src/features/profile/manifest.ts
  service/frontend/src/shared/money/money.ts
  service/frontend/e2e/tests/cv.spec.ts
  service/frontend/e2e/tests/profile.spec.ts
  docs/mockups/cv-editor.html

  # -- frontend --
  service/frontend/package.json
  service/frontend/package-lock.json
  service/frontend/Dockerfile
  service/frontend/README.md
  service/frontend/src/shared/api/schema.gen.ts
  service/frontend/src/app/registry.ts
  service/frontend/e2e/package.json
  service/frontend/e2e/package-lock.json

  # -- extension --
  extension/package.json
  extension/package-lock.json
  extension/README.md
  extension/Dockerfile
  extension/src/manifest.ts
  extension/src/theme.ts
  extension/src/shared/listing.ts
  extension/src/shared/messages.ts
  extension/src/shared/api/schema.gen.ts
  extension/src/background/remote.ts
  extension/src/background/jobs.ts
  extension/src/background/download.ts
  extension/src/content/pagetext.ts
  extension/src/sidepanel/CvSection.tsx
  extension/src/sidepanel/useRemote.ts
  extension/e2e/tailor.spec.ts
  extension/test/fixtures/pages/careers/senior-go-engineer.html
  docs/mockups/extension-tailor.html
  extension/vite.autofill.config.ts
  extension/src/shared/autofill.ts
  extension/src/autofill/index.ts
  extension/src/autofill/scan.ts
  extension/src/autofill/fill.ts
  extension/src/autofill/sensitive.ts
  extension/src/background/autofill.ts
  extension/src/sidepanel/ApplicationSection.tsx
  extension/e2e/autofill.spec.ts
  extension/test/fixtures/pages/apply/greenhouse-style.html
  docs/mockups/extension-autofill.html

  # -- jobs --
  service/backend/internal/modules/jobs/migrations/00002_listings.sql
  service/backend/internal/modules/jobs/api/api.gen.go
  service/backend/internal/modules/jobs/contract/contract.go
  service/backend/internal/modules/jobs/extraction/extraction.go
  service/backend/internal/modules/jobs/testdata/capture.json
  service/frontend/src/features/jobs/manifest.ts
  service/frontend/src/shared/registry/slots.ts
  service/frontend/e2e/tests/jobs.spec.ts
  service/frontend/e2e/ai-fixtures/jobs.extract.json
  docs/mockups/jobs.html

  # -- CV import and improvement suggestions (slice-import) --
  service/backend/internal/modules/candidate/migrations/00003_imports_and_suggestions.sql
  service/backend/internal/modules/candidate/background.go
  service/backend/internal/modules/candidate/importing/structure.go
  service/backend/internal/modules/candidate/importing/testdata/sample-cv.pdf
  service/backend/internal/modules/candidate/suggesting/analyse.go
  service/backend/internal/modules/candidate/testdata/import_structure.json
  service/frontend/src/features/cv-import/manifest.ts
  service/frontend/src/features/cv-suggestions/manifest.ts
  service/frontend/e2e/tests/cv-import.spec.ts
  service/frontend/e2e/tests/cv-suggestions.spec.ts
  service/frontend/e2e/ai-fixtures/candidate.import_structure.json
  service/frontend/e2e/ai-fixtures/candidate.suggest.json
  docs/mockups/cv-import.html

  # -- tailoring --
  service/backend/internal/modules/tailoring/module.go
  service/backend/internal/modules/tailoring/api/api.gen.go
  service/backend/internal/modules/tailoring/migrations/00002_tailorings.sql
  service/backend/internal/modules/tailoring/domain/honesty.go
  service/backend/internal/modules/tailoring/aitask/schema.go
  service/backend/internal/modules/tailoring/worker/worker.go
  service/backend/internal/platform/contracts/jobs.go
  service/backend/internal/platform/contracts/tailoring.go
  service/backend/internal/platform/cvdoc/letter.go
  service/backend/internal/platform/cvdoc/templates/letter.html.tmpl
  service/backend/internal/app/contracts.go
  service/frontend/src/features/tailoring/manifest.ts
  service/frontend/src/features/tailoring/TailorSlot.tsx
  service/frontend/e2e/tests/tailoring.spec.ts
  service/frontend/e2e/support/sample-cv.json
  service/frontend/e2e/ai-fixtures/tailoring.tailor.json
  service/frontend/e2e/ai-fixtures/tailoring.cover_letter.json
  docs/mockups/tailoring.html

  # -- autofill and answer library (slice-autofill) --
  service/backend/internal/modules/autofill/api/api.gen.go
  service/backend/internal/modules/autofill/migrations/00002_plans_and_answers.sql
  service/backend/internal/modules/autofill/domain/sensitive.go
  service/backend/internal/modules/autofill/domain/sensitive_test.go
  service/backend/internal/modules/autofill/domain/kinds.go
  service/backend/internal/modules/autofill/domain/aicheck.go
  service/backend/internal/modules/autofill/planner/planner.go
  service/backend/internal/modules/autofill/forms_test.go
  service/backend/internal/modules/autofill/testdata/forms/single-page.json
  service/frontend/src/features/answers/manifest.ts
  service/frontend/e2e/tests/answers.spec.ts
  service/frontend/e2e/ai-fixtures/autofill.draft.json
  docs/mockups/answers.html

  # -- infra and ci --
  infra/homelab/README.md
  infra/homelab/compose.yml
  infra/homelab/compose.ci.yml
  infra/homelab/compose.ai-fixtures.yml
  infra/homelab/proxy/Dockerfile
  infra/homelab/proxy/nginx.conf
  infra/homelab/proxy/security-headers.conf
  infra/homelab/proxy/unavailable.html
  infra/homelab/db-bootstrap/Dockerfile
  infra/homelab/db-bootstrap/bootstrap.sh
  infra/homelab/tests/smoke.sh
  infra/aws/README.md
  scripts/stack.ps1
  scripts/stack.sh
  scripts/init-local-secrets.ps1
  scripts/init-local-secrets.sh

  # -- final polish --
  service/backend/internal/app/server.go
  service/backend/internal/modules/autofill/migrations/00003_plan_cover_letter_file.sql
  service/backend/internal/modules/identity/migrations/00003_owner_locale_saved.sql
  scripts/check-theme-sync.mjs
  scripts/check-theme-sync.test.mjs

  # -- reminders and inbox (slice-reminders) --
  service/backend/internal/modules/inbox/module.go
  service/backend/internal/modules/inbox/api/api.gen.go
  service/backend/internal/modules/inbox/store/postgres.go
  service/backend/internal/modules/jobs/migrations/00003_reminders.sql
  service/backend/internal/modules/jobs/domain/reminders.go
  service/backend/internal/modules/jobs/commands/createreminders/createreminders.go
  service/frontend/src/features/inbox/manifest.ts
  service/frontend/src/features/inbox/InboxBell.tsx
  service/frontend/src/features/settings/RemindersSection.tsx
  service/frontend/e2e/tests/inbox.spec.ts
  docs/mockups/inbox.html

  # -- LinkedIn profile import and the extension's light theme (linkedin-import) --
  service/backend/internal/modules/candidate/commands/createprofileimport/createprofileimport.go
  service/backend/internal/modules/candidate/importing/profile.go
  service/backend/internal/modules/candidate/importing/profile_test.go
  extension/src/shared/profile.ts
  extension/src/content/profile.ts
  extension/src/background/profile.ts
  extension/src/sidepanel/ProfileSection.tsx
  extension/e2e/profile.spec.ts
  extension/e2e/appearance.spec.ts
  extension/test/fixtures/profile/en/main.html
  extension/test/fixtures/profile/en/details-experience.html
  docs/mockups/extension-profile-import.html

  # -- interview preparation (slice/interview-prep, D-30) --
  service/backend/internal/modules/tailoring/migrations/00003_interview_prep.sql
  service/backend/internal/modules/tailoring/domain/prep.go
  service/backend/internal/modules/tailoring/domain/prepcheck.go
  service/backend/internal/modules/tailoring/domain/basic.go
  service/backend/internal/modules/tailoring/aitask/prep.go
  service/backend/internal/modules/tailoring/worker/prep.go
  service/backend/internal/modules/tailoring/rendering/prep.go
  service/backend/internal/modules/tailoring/rendering/messages/en.json
  service/backend/internal/modules/tailoring/rendering/messages/hu.json
  service/backend/internal/modules/tailoring/rendering/messages/de.json
  service/frontend/src/features/tailoring/components/InterviewPrepPanel.tsx
  service/frontend/src/features/tailoring/components/PracticeMode.tsx
  service/frontend/e2e/tests/interview-prep.spec.ts
  service/frontend/e2e/ai-fixtures/tailoring.interview_prep.json
  docs/mockups/interview-prep.html

  # -- automatic application tracking (auto-applied) --
  service/backend/internal/modules/jobs/migrations/00004_status_origin.sql
  extension/src/shared/sent.ts
  extension/src/autofill/sent.ts
  extension/src/background/sentMachine.ts
  extension/src/background/sent.ts
  extension/src/sidepanel/SentNotice.tsx
  extension/src/sidepanel/useSent.ts
  extension/e2e/sent.spec.ts
  extension/test/fixtures/pages/sent/listing-with-newsletter.html
  extension/test/fixtures/pages/sent/apply.html
  extension/test/fixtures/pages/sent/thanks.html
  docs/mockups/extension-auto-applied.html

  # -- production Blue/Green rollout and OIDC sign-in --
  deploy/deploy.yml
  infra/homelab/compose.prod.yml
  infra/homelab/deploy/push-images.sh
  infra/homelab/proxy/upstreams.conf
  infra/homelab/proxy/site/version.json
  infra/homelab/proxy/bin/40-cve-proxy-env.sh
  infra/homelab/proxy/bin/cvenhanced-reload
  service/backend/config/config.prod.yml
  service/backend/internal/modules/identity/migrations/00004_oidc_sessions.sql
  service/backend/internal/modules/identity/store/sessions.go
  service/frontend/src/shared/api/queries.ts
  service/frontend/src/shared/auth/mutations.ts
  service/frontend/src/shared/auth/SignInScreen.tsx

  # -- editorial atelier UI refresh --
  service/frontend/src/styles/global.css
  service/frontend/src/styles/layout.css

  # -- tailored CV target page count --
  service/backend/internal/platform/cvdoc/pagecount.go
  service/backend/internal/modules/tailoring/migrations/00004_target_pages.sql

  # -- job discovery, sources, search profile and alerts --
  service/browser/Dockerfile
  service/browser/package.json
  service/browser/package-lock.json
  service/browser/src/server.ts
  service/browser/scripts/live-check.sh
  service/backend/internal/platform/browserfetch/browserfetch.go
  service/backend/internal/platform/geo/geo.go
  service/backend/internal/platform/lang/lang.go
  service/backend/internal/app/alerts_feed.go
  service/backend/internal/app/reextract.go
  service/backend/internal/modules/identity/migrations/00005_owner_locale_de.sql
  service/backend/internal/modules/listings/module.go
  service/backend/internal/modules/listings/api/api.gen.go
  service/backend/internal/modules/listings/migrations/00001_create_schema.sql
  service/backend/internal/modules/listings/migrations/00002_tables.sql
  service/backend/internal/modules/listings/migrations/00003_drop_run_requests_of_disabled_sources.sql
  service/backend/internal/modules/listings/migrations/00004_listing_description_trimmed.sql
  service/backend/internal/modules/listings/migrations/00005_listing_state.sql
  service/backend/internal/modules/listings/migrations/00006_required_languages.sql
  service/backend/internal/modules/alerts/module.go
  service/backend/internal/modules/alerts/api/api.gen.go
  service/backend/internal/modules/alerts/migrations/00001_create_schema.sql
  service/backend/internal/modules/alerts/migrations/00002_tables.sql
  service/backend/internal/modules/alerts/migrations/00003_digest.sql
  service/frontend/src/features/discover/manifest.ts
  service/frontend/src/features/search-profile/manifest.ts
  service/frontend/src/features/sources/manifest.ts
  service/frontend/src/features/alerts/manifest.ts
  service/frontend/e2e/tests/discover.spec.ts
  service/frontend/e2e/tests/search-profile.spec.ts
  service/frontend/e2e/tests/sources.spec.ts
  service/frontend/e2e/tests/alerts.spec.ts
  service/frontend/e2e/tests/fixtures/cv.pdf
  infra/homelab/test/listings-seed.sql
  infra/homelab/test/seed-listings.sh

  # -- built-in OIDC Identity Provider (service/idp) --
  service/idp/go.mod
  service/idp/go.sum
  service/idp/Dockerfile
  service/idp/.golangci.yml
  service/idp/cmd/idp/main.go
  service/idp/internal/config/config.go
  service/idp/internal/migrations/00001_initial.sql
  service/idp/internal/password/password.go
  service/idp/internal/store/store.go
  service/idp/internal/store/postgres.go
  service/idp/internal/oidc/service.go
  service/idp/internal/web/handler.go
  service/idp/internal/web/templates.go
  service/idp/scripts/lint.sh
  service/idp/scripts/test.sh
  infra/homelab/compose.external-idp.yml
  infra/homelab/compose.local-owner.yml
  service/frontend/e2e/compose.idp.yml
  service/frontend/e2e/playwright.idp.config.ts
  service/frontend/e2e/oidc/idp-auth.spec.ts

)

fail=0
for p in "${required[@]}"; do
  if [[ $p == */ ]]; then
    [ -d "$p" ] || { echo "missing folder: $p"; fail=1; }
  else
    [ -f "$p" ] || { echo "missing file: $p"; fail=1; }
    # Present but untracked (an ignore rule, a forgotten git add) passes locally and fails in CI.
    git ls-files --error-unmatch -- "$p" > /dev/null 2>&1 || { echo "not tracked by git: $p"; fail=1; }
  fi
done

# Every tracked shell script is executable in git (mode 100755): CI and Linux run them directly,
# and Windows checkouts do not keep the bit on their own.
while read -r mode _ _ path; do
  [ "$mode" = 100755 ] || { echo "not executable in git: $path (git update-index --chmod=+x $path)"; fail=1; }
done < <(git ls-files -s -- '*.sh')

# The extension's copy of the web app's theme still equals it (scripts/check-theme-sync.mjs).
if command -v node > /dev/null 2>&1; then
  node scripts/check-theme-sync.mjs > /dev/null || fail=1
else
  echo "node is needed for scripts/check-theme-sync.mjs"; fail=1
fi

actual=$(sha256sum docs/general-rules.md | cut -d' ' -f1)
if [ "$actual" != "$GENERAL_RULES_SHA256" ]; then
  echo "docs/general-rules.md differs from the recorded copy (sha256 $actual)."
  echo "Project-specific rules belong in CLAUDE.md; the shared file stays unchanged."
  fail=1
fi

# No large files in git (a 351 MB crash dump once went into another project): every tracked file over
# 5 MB fails, unless it is listed here with the reason it has to be in git.
large_allowed=()
while IFS= read -r -d '' f; do
  [ -f "$f" ] || continue
  size=$(wc -c < "$f")
  if [ "$size" -gt $((5 * 1024 * 1024)) ] && [[ " ${large_allowed[*]} " != *" $f "* ]]; then
    echo "tracked file over 5 MB: $f ($size bytes)"; fail=1
  fi
done < <(git ls-files -z)

./scripts/check-public-safe.sh || fail=1

[ "$fail" = 0 ] && echo "Structure OK (${#required[@]} paths, general rules unchanged)"
exit "$fail"
