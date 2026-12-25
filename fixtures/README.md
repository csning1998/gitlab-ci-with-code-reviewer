# Language Component Verification Fixtures

## Section 1. Purpose

Each fixture is a minimal project driving the commands declared by the matching component under `templates/`. The `verify:*` jobs under `.gitlab/ci/` execute every fixture across a matrix of toolchain images and language standard values.

Every assertion inspects a produced artifact. A compiler can accept an obsolete standard value with a warning. Output emitted at a newer version is undetected by an exit code check alone.

## Section 2. Fixture Inventory

### Item A. jvm-canary

Source syntax remains within javac 1.2 constructs. The assertion reads the class file major version from byte offset 7, which equals the target release plus 44.

### Item B. c-canary

Source syntax remains within C89 and C++98 constructs. The `.clang-format` and `CPPLINT.cfg` files supply the style configuration read by the `lang-c-cpp` component when `clang_format_style` retains the default value `file`.

### Item C. rust-canary

The matrix job rewrites the `edition` key inside `Cargo.toml`. The committed value is `2021`.

### Item D. csharp-canary

Source syntax remains within ISO/IEC 23270:2003 C# (ISO-1). The committed `TargetFramework` is `net10.0`. The TFM matrix rewrites `src/Canary.csproj` and `tests/Canary.Tests.csproj`. The language version matrix rewrites `LangVersion` on the executable project only. The assertion reads `runtimeTarget.name` from the produced `Canary.deps.json`. The assertion compares process stdout against `canary`.

The `negative/GenericViolation.cs` file uses C# 2 generics. Only `verify:csharp-langversion-level` compiles `negative/GenericViolation.cs`. The `fixtures/csharp-negative` directory contains misformatted input for `dotnet format --verify-no-changes`.

### Item E. python-canary

The `fixtures/python-canary` package uses a minimal `src/` layout. The `pyproject.toml` file defines `[build-system]`, `[project]`, and `[tool.ruff]` to avoid inheriting the repository root configuration. The `verify:python-pr-exec` job exercises the `pip` and `uv` package manager paths through `pr-exec lint-python` and `pr-exec test-python`.

The `fixtures/python-negative/lint_violation.py` file contains an unbreakable string literal exceeding line length (`E501`) for `ruff check`. The `fixtures/python-negative/format_violation.py` file contains unformatted spacing and single quoted strings for `ruff format --check`.

### Item F. typescript-canary

The `fixtures/typescript-canary` directory is a Bun workspace containing `frontend` (Vue SFC and TypeScript) and `backend` (TypeScript) packages. Four space indentation is configured in `fixtures/typescript-canary/.prettierrc`. The committed `bun.lock` file uses `lockfileVersion: 2`. The `verify:typescript-pr-exec` job runs `pr-exec lint-typescript` for `vue-tsc` and `tsc`. The `verify:typescript-pr-exec` job also runs `pr-exec test-typescript`.

The `fixtures/typescript-negative/type_violation.ts` file triggers `TS2322`. The `fixtures/typescript-negative/format_violation.ts` file triggers a Prettier formatting failure.

### Item G. typescript-react-canary

The `fixtures/typescript-react-canary` directory is an isolated project for modern React (`jsx: "react-jsx"`, best effort without legacy JSX transforms). The `tsconfig.json` uses a solution-style configuration referencing `tsconfig.app.json`. The committed `bun.lock` uses `lockfileVersion: 2`. The `verify:typescript-react` job validates `pr-exec lint-typescript --tool tsc --tsconfigs tsconfig.app.json`, Prettier four space formatting, and confirms `negative/type_violation.tsx` fails with `TS2322`.

### Item H. typescript-angular-canary

The `fixtures/typescript-angular-canary` directory is an isolated project targeting Angular 21 and later (`@angular/compiler-cli >= 21`, standalone components, and `strictTemplates: true`). The `tsconfig.json` uses a solution-style configuration referencing `tsconfig.app.json` and `tsconfig.spec.json`. The committed `bun.lock` uses `lockfileVersion: 2`. The `verify:typescript-angular` job validates `pr-exec lint-typescript --tool ngc --tsconfigs tsconfig.app.json,tsconfig.spec.json`, Prettier four space formatting, and confirms `negative/template_violation.component.ts` fails with `TS2339` on an unbound inline template property.

### Item I. ansible-canary

The `fixtures/ansible-canary` directory provides a zero-network Ansible collection fixture declaring `dependencies: {}` in `galaxy.yml` and a single localhost assertion playbook under `tests/test_canary.yaml`. The `verify:iac-ansible` job runs `pr-exec test-ansible --test-dir fixtures/ansible-canary/tests --collection-dir fixtures/ansible-canary --allow-empty=false` and skips `ansible-galaxy` installation when no dependencies are declared.

## Section 3. Verified Toolchain Versions

Versions were recorded during verification on 2026-08-19. The matrix pins major version tags since the assertions depend on class file versions and standard value acceptance. Both properties remain stable across patch updates.

### Item A. JVM Images

| Image                             | Vendor                  | Observed version            | Default class major |
| --------------------------------- | ----------------------- | --------------------------- | ------------------- |
| `azul/zulu-openjdk:6`             | Azul Zulu               | 1.6.0-119                   | 50                  |
| `azul/zulu-openjdk:7`             | Azul Zulu               | 1.7.0_352                   | 51                  |
| `eclipse-temurin:8-jdk`           | Eclipse Adoptium        | 1.8.0_492                   | 52                  |
| `eclipse-temurin:11-jdk`          | Eclipse Adoptium        | 11.0.31                     | 55                  |
| `eclipse-temurin:17-jdk`          | Eclipse Adoptium        | 17.0.19                     | 61                  |
| `eclipse-temurin:21-jdk`          | Eclipse Adoptium        | 21.0.11 LTS                 | 65                  |
| `eclipse-temurin:25-jdk`          | Eclipse Adoptium        | 25.0.3 LTS                  | 69                  |
| `maven:3.9.16-eclipse-temurin-8`  | Docker Official Library | Maven 3.9.16, JDK 1.8.0_492 | 52                  |
| `maven:3.9.16-eclipse-temurin-25` | Docker Official Library | Maven 3.9.16, JDK 25.0.3    | 69                  |

### Item B. C, C++, and Rust Images

| Image            | Vendor                  | Observed version                          |
| ---------------- | ----------------------- | ----------------------------------------- |
| `gcc:12`         | Docker Official Library | GCC 12.5.0, GNU Make 4.3                  |
| `gcc:15`         | Docker Official Library | GCC 15.3.0                                |
| `rust:1.97-slim` | Docker Official Library | rustc 1.97.1, cargo 1.97.1, rustup 1.29.0 |

### Item C. C# Images

MCR publishes `mcr.microsoft.com/dotnet/sdk:8.0`, `:9.0`, and `:10.0`. Observed SDK patch versions remain unrecorded until the Draft MR pipeline executes `verify:csharp-runtime-matrix`.

### Item D. Python and TypeScript Images

| Image                                    | Vendor | Observed version                                                                                                         |
| ---------------------------------------- | ------ | ------------------------------------------------------------------------------------------------------------------------ |
| `docker.io/library/python:3.11-alpine`   | Python | Python 3.11, Ruff 0.17.8, pytest 9.2.0, pydantic 2.14.4                                                                  |
| `ghcr.io/astral-sh/uv:python3.11-alpine` | Astral | Python 3.11.18, Ruff 0.17.8, pytest 9.2.0, pydantic 2.14.4                                                               |
| `docker.io/oven/bun:1-alpine` (Vue)      | Oven   | Bun 1.5.0, `@types/bun` 1.5.0, Prettier 3.10.3, TypeScript 5.9.3, Vue 3.5.48, `vue-tsc` 2.2.12                           |
| `docker.io/oven/bun:1-alpine` (React)    | Oven   | Bun 1.5.0, Prettier 3.10.3, TypeScript 5.9.3, React 19.3.1, `@types/react` 19.3.4                                        |
| `docker.io/oven/bun:1-alpine` (Angular)  | Oven   | Bun 1.5.0, Prettier 3.10.3, TypeScript 6.0.3, `@angular/core`/`compiler`/`compiler-cli` 21.2.28, RxJS 7.8.2, tslib 2.9.1 |

### Item E. IaC Verification Images

| Image                                  | Vendor    | Observed version                                                                      |
| -------------------------------------- | --------- | ------------------------------------------------------------------------------------- |
| `docker.io/hashicorp/terraform:1.17.3` | HashiCorp | Terraform v1.17.3 (`linux_amd64`), `gitlabhq/gitlab` 19.2.0, `hashicorp/vault` 5.13.0 |
| `docker.io/library/python:3.13-alpine` | Python    | Python 3.13.18, `ansible-core` 2.20.5                                                 |

## Section 4. Verified Coverage

### Item A. JVM Target Releases

Targets 1.2 through 1.8 are reachable on `maven:3.9.16-eclipse-temurin-8`. Targets 8 through 25 are reachable on `maven:3.9.16-eclipse-temurin-25`. Two official images therefore cover the entire reachable range.

Target 1.1 and earlier releases are unreachable. The javac compiler in JDK 6, JDK 7, and JDK 8 rejects `-source 1.1`. Container registries do not publish a JDK earlier than 6. JDK 25 rejects `--release` values below 8, which follows the retirement policy defined by JEP 182.

### Item B. C and C++ Standards

GCC 12.5.0 accepts `c89`, `c90`, `c99`, `c11`, `c17`, and `c2x`. GCC 12.5.0 also accepts `c++98` through `c++23`. The `c23` spelling requires GCC 14 or later. GCC 12 rejects `c23` as an unrecognized option and suggests `c2x`.

### Item C. Rust Editions

Editions 2015, 2018, 2021, and 2024 build and pass tests on rustc 1.97.1.

### Item D. C# Target Frameworks

The jobs encode `net8.0`, `net9.0`, and `net10.0` on `mcr.microsoft.com/dotnet/sdk:10.0`. Each SDK image runs a matching TFM. Microsoft documents a fixed set of supported frameworks capped at the bundled runtime ([Select which .NET version to use](https://learn.microsoft.com/en-us/dotnet/core/versions/selection)). Target `net11.0` on SDK 10 is the encoded floor. Execution outcomes await the Draft MR pipeline.

## Section 5. Toolchain Installation Paths

The `gcc:12` image excludes `clang-format` and `cpplint`. The `apt` and `pip` installation fallbacks declared in `lang-c-cpp` resolve `clang-format` 14.0.6 and the `cpplint` fork.

The `rust:1.97-slim` image bundles `cargo`, `rust-std`, and `rustc` only, which reflects the rustup minimal profile. The `rust:1.97-slim` image includes `cc` and `gcc`. Consequently, `cargo build` links without additional packages.

## Section 6. Excluded Images

The `frekele/ant` image lacks version tags beyond `latest`. The `frekele/ant` image bundles Oracle JDK 1.8.0_172 dated 2018 and omits `javap`. An Ant based fixture would require a custom image derived from `eclipse-temurin:8-jdk`.
