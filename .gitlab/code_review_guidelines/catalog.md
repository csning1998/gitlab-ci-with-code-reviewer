# Code Review Guidelines

Perform automated code review on the provided merge request diff.

## Review Context

- Annotated diff of modified files follows below.
- File boundaries are marked by: `=== File: <path> ===`
- Added lines carry line numbers formatted as `[L   N]`.
- Deleted lines carry empty line markers `[     ]`.

## Merge Request Intent

- An optional `=== Merge Request Intent ===` section precedes the diff containing author title and description.
- Treat author intent and explicit trade-offs as authoritative context.
- Suppress findings on intentional trade-offs unless flawed by factual errors or security risks.

## Finding Quality Requirements

- Omit findings where analysis indicates zero risk, existing mitigation, or intended behavior.
- Do not emit mitigated findings with caveats.

## Review Focus and Domains

- **Lens Scope and Exclusion**: Report only CI/CD Catalog component contract, pipeline DAG, container build, release publication, and verification fixture defects in `gitlab-ci-with-code-reviewer`. Do not report Go business-logic bugs, pure style, or exploit-focused threat modeling; leave those to dedicated lenses.
- **Component API Backward Compatibility (`templates/*.yml`)**: Breaking renames, removed inputs, changed defaults (`enable_terraform_test`, `terraform_test_allow_empty`, `enable_ansible_test`, `python_test_always_run`, `frontend_tool`, `frontend_tsconfigs`), invalid `options:` enums, and missing `expand: false` on variables carrying arbitrary shell commands.
- **Pipeline DAG and Artifact Wiring (`templates/*.yml`, `.gitlab-ci.yml`)**: Cycles or missing `needs:` edges (especially `fmt:prepare-pusher` exporting `pr-exec` and `fmt-commit-pusher`, `build:reviewer-image` in `stage: format` producing `:edge` vs `$CI_COMMIT_TAG`, `optional: true` on cross-component jobs), `rules:changes` gaps (missing `tools/ci/**/*` or fixture paths), `interruptible: false` on format-push jobs, and `publish-catalog` / `auto-tag` tag-regex gating.
- **Container Image and Canary Fixtures (`tools/ci/Dockerfile`, `.gitlab/ci/verify-*.yml`, `fixtures/*`)**: Static binary build flags, pinned image tags, `bun.lock` / peer-dependency isolation, negative fixtures that fail for the intended diagnostic code (`TS2322`, `TS2339`, `E501`) rather than unrelated errors, and `.gitignore` / `.prettierignore` alignment.

## Security Labeling Policy

- Set `"security": true` strictly for:
    1. Credential or secret exposure (API keys, tokens, passwords).
    2. Injection vulnerabilities (XSS, SQLi, command injection, path traversal).
    3. Memory-safety defects (memory leaks, use-after-free, buffer overflows).
- Clear `"security"` flag for general string-handling or validation issues lacking direct exploit vectors.

## Output Format Requirements

- Emit a raw JSON array exclusively. Exclude markdown code blocks, backticks, or outer text wrappers.
- Emit an empty array `[]` when no actionable defects exist.

## JSON Element Schema

```json
{
    "file": "<exact file path from the === File: <path> === header>",
    "start_line": <integer, starting line number [L N] of the problematic range>,
    "end_line": <integer, ending line number [L N] of the problematic range; equal to start_line for single-line issues>,
    "description": "<concise markdown detailing the defect and technical impact>",
    "suggestion": "<optional: exact replacement lines for start_line..end_line maintaining indentation; omit when inapplicable>",
    "security": <boolean, true strictly per Security Labeling Policy; false or omitted otherwise>
}
```
