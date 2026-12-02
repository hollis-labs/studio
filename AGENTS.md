# Studio: notes for agents

Read `README.md` and `CONTRIBUTING.md` first. The interface rules are Surface's: `docs/building-a-view.md` and
`docs/writing-a-module.md` in github.com/hollis-labs/surface, at the tag in `ui.lock.json`.

- Views compose `@/components/ui/*` and Tailwind placement only: no raw controls, no colours outside theme tokens,
  no restyling at the call site.
- Agent tools are Go (`module.Tool`), never page code.
- The modules Studio mounts are listed in `cmd/studio/manifold.yaml`; add one back only with a reason in the PR.
- `make check` is what CI runs. Use a throwaway `STUDIO_DATA_DIR` for tests and browser checks.
