# Instructions for AI agents

Smurf is a Go CLI that puts Docker (`sdkr`), Helm (`selm`) and Terraform (`stf`) behind one interface.

## Using smurf

- To inspect, prefer the MCP server: `smurf mcp`. All of its tools are read-only.
- In a shell, add `-o json` to `stf plan`, `stf drift`, `selm diff`, `selm upgrade`, `deploy`, `sdkr scan`, `selm status`, `selm list` and `selm history`. Stdout then holds one document, and logs go to stderr.
- Trust the exit code: `0` is success and `1` is failure. `stf plan` and `selm diff` return `2` when changes are pending if you add `--detailed-exitcode`.
- Look before you change anything:

| Before | Run |
|---|---|
| `smurf stf apply` | `smurf stf plan --out reviewed.tfplan`, then `smurf stf apply reviewed.tfplan` |
| `smurf selm upgrade` | `smurf selm diff` with the same chart, `--values` and `--set`, and `smurf selm status` |
| `smurf sdkr push` | `smurf sdkr scan <image> --fail-on high` |

- For several directories, run `smurf stf plan --dir 'infra/*' --out tfplan`, show the result, then `smurf stf apply --dir 'infra/*' --plan tfplan`. That applies exactly what was shown, without asking. Without `--plan`, `apply` plans again before each directory, so leave out `--auto-approve` unless the person agreed.
- Ask the person before you run `apply`, `destroy`, `upgrade`, `rollback`, `uninstall`, `push` or `deploy`, or add `--auto-approve` or `--yes`. Check the Kubernetes context and the cloud account first.
- Before `smurf deploy`, run it with `--dry-run`. If the release uses `--kustomize` or extra values files, pass the same ones to `selm diff` and `selm upgrade`.
- Do not decrypt files that SOPS encrypted, and do not print `selm template` output made from them.
- A plan file and `stf show --json` contain secrets in clear text. Do not print or commit them.

## Changing smurf

- `cmd/` holds Cobra commands without business logic. `internal/` holds the logic and never imports Cobra.
- `make` builds, `make test` runs the unit tests, and `make vet` checks the code.
- After changing a command, run `make docs`. The files in `docs/sm/docs/cli` are generated.
- Start other programs with `utils.Command`, not `exec.Command`.
- Every action on Helm goes through `newActionConfig` in `internal/helm/engine.go`. That file also holds the choices that keep Helm 3 releases working.
- The full command reference, test layers and known pitfalls are in [.claude/skills/smurf/SKILL.md](.claude/skills/smurf/SKILL.md). The rules for pull requests are in [CONTRIBUTING.md](CONTRIBUTING.md).
