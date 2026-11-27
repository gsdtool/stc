# Scaffolding tools compared with stc

Research of 2026-11-27: how similar generators work, what stc can borrow, and what to avoid.

## 1. Comparison

| Tool | Templates / language | Params | Composition / sharing | Editing existing files | Dry run / conflicts / atomicity | Hooks / testing | Updating later |
|---|---|---|---|---|---|---|---|
| Yeoman | JS generator class, EJS | Inquirer prompts in code | `composeWith`; all composed generators share one in-memory fs; npm | `this.fs` edits in code | Conflicter prompts per file (overwrite, skip, diff, force) | `install()`/`end()`; yeoman-test | none |
| Plop | plopfile.js, Handlebars | Inquirer; actions can be a function of the answers | `setGenerator`, npm packs | `modify`/`append` by regex `pattern` | `skipIfExists`, `abortOnFail`; no dry run found | custom actions | none |
| Hygen | `_templates/gen/action/*.ejs.t` with frontmatter | `prompt.js` | folders in the repo | `inject:` with `before`/`after` regex, `skip_if`, `prepend`/`append`/`line_at` | per file | `sh:` frontmatter | none |
| Cookiecutter (+Cruft) | dir + `cookiecutter.json`, Jinja | flat JSON, choices | git URL; no composition | none | writes directly | pre/post hooks | Cruft: `check` exits 1 when stale, `diff`, `update` |
| Copier | `copier.yml`, Jinja | types (bool/int/float/str/yaml/json/path), `validator`, `when`, `multiselect`, `secret`, computed via `when: false` | several templates, one answers file each; `_external_data` | none | `_skip_if_exists` | `_tasks`; `_migrations`; unsafe features need `--trust` (exit 4) | `update` = 3-way regenerate and reapply diff; conflicts inline or `.rej`; `recopy` |
| Nx generators | TS code on a virtual Tree | JSON Schema | generators call generators; npm plugins | code on the Tree; tsquery AST | `--dry-run`; Tree batches changes before disk; `formatFiles` | `nx migrate` → `migrations.json` | migration generators |
| Angular schematics | TS rules on a Tree | JSON Schema | `externalSchematic`, npm | `ast-utils` `Change[]` | Tree is a staging area; DryRunSink; merge strategies | unit tests on the Tree | `ng update` migrations |
| Rails | Thor, ERB `.tt` | CLI args and options | `hook_for`, fallbacks; app overrides in `lib/templates` | `inject_into_file after:` sentinel, `route` | `--pretend`, `--force`, `--skip` | generator test helpers | `rails destroy` reverses a generator, injections included |
| Backstage | `template.yaml` (Entity), Nunjucks | JSON Schema forms over several pages | steps/actions; catalog | actions | Dry Run in the template editor | steps | none |
| Scaffold (hay-kot) | `scaffold.yaml`, Go text/template | text, multi, loop, confirm, select; `validate` (required, min/max, `match` regex); `when`; `computed`; presets | git; rc file defaults | `inject` at a `strings.Contains` match, **all matches**, before or after | — | `post_scaffold` hook (run_hooks never/prompt); snapshot testing | none |
| Projen | TS code synthesizes files | code | npm | owns its files | files read-only; CI anti-tamper check | — | re-synth |
| Kickstart | `template.toml`, Tera | regex validation, `only_if`; `validate` command | — | none | — | `cleanup` | none |
| Boilr | `project.json`, Go templates | JSON prompts | — | none | — | — | none (unmaintained, forked) |
| gonew | plain Go module | none | any module | rewrites module/import paths | — | — | none |
| cargo-generate | Liquid | regex placeholders; `[conditional]` | git | none | — | Rhai hooks | none |
| dotnet new | `template.json` | typed symbols; `sourceName` | NuGet; constraints | none | `--dry-run`; `--force` needed to touch existing files | postActions; TemplateVerifier snapshot tests | `dotnet new update` (template packages only) |

## 2. Ideas worth borrowing, best first

1. **Trust for source commands** (Copier `--trust`, exit 4; Scaffold `run_hooks: never|prompt`). Today a source's `data` and
   `after` commands run like the project's own; only the README warns. Add `trust: true` per source in `config.yaml` and refuse
   an untrusted source kind with a command, in `openProject` or `loadKind`. Cheap, a real safety gain, fits every principle.
2. **Raw files and other delimiters** (Scaffold per-glob `left`/`right`; Rails `<%%`). Go text/template breaks on Helm charts,
   GitHub Actions `${{ }}`, Vue/Handlebars and Go templates themselves. Options: `delims: ["[[", "]]"]` in kind.yaml (or per
   glob), and/or copying non-`.tmpl` files verbatim (today they are ignored, plan.go). Both fit.
3. **Contents in dry run** (Yeoman's diff on conflict; Nx and Angular dry runs from their Tree). The plan is in memory, so
   `-dry-run -diff` can print unified diffs of creates and inserts, and `-json` can carry the content. Fits fully.
4. **Golden output for examples** (TemplateVerifier, Scaffold snapshots, Rails test helpers). `stc check -update` writes each
   example's planned output under `.stc/kinds/<k>/testdata/<example>/`; `stc check` compares. Catches template regressions,
   not just parse errors. Fits; writes only on explicit request.
5. **Param `pattern`/`min`/`max`** (Scaffold `validate.match`, cargo-generate and Kickstart regex, Copier `validator`).
   Checked in `resolve`; refusals still don't print the value. Fits.
6. **Computed locals** (Copier `when: false` defaults, Scaffold `computed`). A `let:` map of templates evaluated after params,
   before data, instead of a `data` command or a repeated expression. Fits.
7. **Provenance and drift check** (Copier answers file, `cruft check` exiting 1). An append-only `.stc/applied.yaml` (kind,
   params, source commit); `stc check -drift` re-plans the records in a scratch tree and reports differences. **Conflicts with
   never-overwrite** if it becomes a Copier-style `update` (3-way merge that rewrites files): keep it report-only or emit a patch.
8. **Undo** (`rails destroy`). Remove created files only if unchanged, inserted lines only if still whole above the marker,
   as one atomic plan. Needs 7. **Touches never-overwrite:** refuse unless content matches byte for byte.
9. **Source upgrade report** (Nx `migrations.json`, Copier `_migrations`). `stc fetch -update` prints kinds whose params were
   added, removed or retyped between commits. Fits. Migration scripts run on the project would break atomicity.
10. **Minimum version** (Copier `_min_copier_version`; dotnet constraints). `stc: ">=1.3"` in config, a clear refusal instead
    of unknown-field errors. Fits.
11. **Insert below the marker** (Scaffold `mode: after`; Hygen `append`/`line_at`). After-mode at a marker fits;
    **end of file without a marker conflicts with marker-only inserts**, skip it.
12. **Interactive prompting** (all JS and Python tools). **Conflicts with design decision 2** (no prompting, scriptable). If
    ever, opt-in `-ask` on a TTY. Low priority.

## 3. What stc already does better

- **Anchor safety:** exactly one marker or a refusal. Scaffold injects at *all* `strings.Contains` matches; rrgen's docs note
  an injection whose anchor misses silently still leaves a compiling file; Hygen's regex anchors don't document a miss.
- **Idempotent inserts by default:** Hygen needs a hand-written `skip_if`.
- **Whole-tree atomicity without code:** only the code-based Nx and Angular Trees stage everything first; Cookiecutter, Copier,
  Plop and Hygen write as they go. stc also undoes a failed write and guards against concurrent edits.
- **Composition with a contract:** an included kind checks params exactly as on the command line. Yeoman's notes call
  composition complex; JHipster moved away from it.
- **Pinned sharing:** a lock of commits. Copier pins by tag; Cookiecutter and Backstage pin nothing.
- **Recipes as data:** strict schema, JSON Schema output. Yeoman, Nx and Schematics generators are code; upkeep of Yeoman
  generators is a common complaint (InfoQ).

## 4. Pain points to avoid

- Fragile update machinery: Copier warns never to hand-edit the answers file, leaves conflict markers or `.rej` files, needs
  `recopy` as a fallback; one team found Cruft not useful for updates.
- Regex or substring anchors: silent misses and multiple matches.
- Remote templates running code by default: Copier made it opt-in with `--trust`.
- Delimiter collisions with the target language.
- Runtime and extension dependencies: Copier's Jinja extensions are installed separately and count as unsafe.
- Abandonment risk of single-maintainer tools: Boilr was forked several times for inactivity.

## Sources

- Copier: https://copier.readthedocs.io/en/latest/updating/, https://copier.readthedocs.io/en/stable/configuring/, https://copier.readthedocs.io/en/latest/comparisons/
- Copier from the user side: https://af.datarobot.com/guides/working-with-copier/
- Cruft: https://github.com/cruft/cruft
- Cookiecutter to Copier: https://guidebook.devops.uis.cam.ac.uk/howtos/copier-migrate
- Hygen: https://unpkg.com/hygen@1.5.6/content/docs/templates.md, https://github.com/jondot/hygen
- rrgen: https://docs.rs/crate/rrgen/0.6.0
- Plop: https://unpkg.com/plop@4.0.5/README.md, https://dev.to/apium_hub/what-is-plop-file-generator-tool-system-3o0m
- Scaffold: https://hay-kot.github.io/scaffold/configuration/scaffold-file.html, https://hay-kot.github.io/scaffold/advanced/hooks.html, https://hay-kot.github.io/scaffold/advanced/testing-scaffolds.html, https://hay-kot.github.io/scaffold/user-guide/scaffold-rc.html
- Nx: https://nx.dev/docs/extending-nx/creating-files, https://nx.dev/docs/extending-nx/modifying-files.md, https://nx.dev/docs/features/automate-updating-dependencies
- Angular schematics: https://github.com/angular/angular-cli/blob/main/packages/angular_devkit/schematics/README.md, https://blog.angular.io/schematics-an-introduction-dc1dfbc2a2b2
- Rails: https://edgeguides.rubyonrails.org/generators.html, https://gem.sh/gems/thor/v1.0.0/files/lib%2Fthor%2Factions%2Finject_into_file.rb
- Backstage: https://backstage.io/docs/features/software-templates/writing-templates, https://backstage.spotify.com/docs/portal/core-features-and-plugins/scaffolder/how-to-guides.md
- dotnet: https://learn.microsoft.com/dotnet/core/tools/dotnet-new, https://github.com/dotnet/templating/wiki/Reference-for-template.json, https://github.com/dotnet/templating
- cargo-generate: https://cargo-generate.github.io/cargo-generate/templates/template_defined_placeholders.html
- Kickstart: https://github.com/Keats/kickstart
- Boilr forks: https://github.com/BidPal/boilr, https://github.com/Ilyes512/boilr
- gonew: https://go.dev/blog/gonew
- Projen: https://github.com/projen/projen
- Yeoman: https://yeoman.io/authoring/file-system, https://yeoman.io/authoring/composability, https://www.infoq.com/articles/yeoman-build-web-app, https://groups.google.com/g/jhipster-dev/c/JKQG8HGY3bU

Not verified against these pages, from general knowledge: the template languages of Yeoman, Plop, Hygen, Backstage, Kickstart
and cargo-generate, and yeoman-test. Unknown: what Hygen does when an anchor misses, and whether Angular rolls back a failed commit.
