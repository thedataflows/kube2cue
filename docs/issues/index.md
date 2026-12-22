---
type: Index
title: Local issues
description: Open kube2cue issues, reserved issue numbers and proof for completed issues.
tags: [kube2cue, issues, review]
---

# Issues

The review IDs refer to the code review of `af23ed7`. Do not reuse an issue
number. Numbers 0001 to 0016 are reserved. The next free number is 0017.

## Open

| Issue | Review | Priority | Summary | Remaining work |
| --- | --- | --- | --- | --- |
| [ISSUE 0012](0012-pin-third-party-workflow-actions-to-reviewed-revisions.md) | M10 | medium | Pin third-party workflow actions to reviewed revisions | The actions use mutable tags again. The SHA pins from `09b6e4a` are historical. Pin reviewed SHAs, run hosted CI and check the SHAs in the job logs |

## Done

These issue files are deleted. All results below are from local runs on
2026-12-22 against the changes made after `af23ed7`. The checks for issues
0003 to 0011, 0014 and 0015 used the compiled CLI.

Rows with a historical check have no current regression check. Their results
remain as proof.

| Issue | Review | Summary | Proof | Regression check |
| --- | --- | --- | --- | --- |
| 0001 | H1 | Replace entire Helm lists on Timoni overrides | `timoni build` passed 28 of 28 cases in both multi-file layouts, with shared and unshared maps. Without the schema fix, both unshared cases with fewer fields fail. | `TestGenerate_TimoniReplacesLists` in [timoni_test.go](../../pkg/convert/timoni_test.go). It evaluates the module with the CUE Go library. The `timoni build` results are historical. |
| 0002 | H2 | Keep snapshot builds out of the release directory | Two `mise run build` runs kept the checksum of a file in `dist/`. The second run removed the stale file from `tmp/dist/`. | Historical |
| 0003 | M1 | Preserve Flux values used by targetPath | `cue export` and `timoni build` returned the mixed-use string byte for byte in both input orders. | [flux_test.go](../../pkg/convert/flux_test.go) |
| 0004 | M2 | Allow non-array items fields on custom resources | A Basket resource kept its map or scalar `items` value in the CUE and Timoni output. | [convert_test.go](../../pkg/convert/convert_test.go) |
| 0005 | M3 | Validate each Kubernetes List item before generation | All five target and layout combinations rejected an invalid List without output. A valid List kept the order `a`, `b`. | [layout_test.go](../../pkg/convert/layout_test.go) |
| 0006 | M4 | Compare numeric values independently of JSON spelling | Equivalent exponents and signed zero passed for both targets. Integers above 2^53 stayed distinct. | [verify_test.go](../../pkg/convert/verify_test.go) |
| 0007 | M5 | Reject directories with competing input markers | The error named both marker paths. Each explicit marker rendered only its own input. All 16 marker checks passed. | [root_test.go](../../cmd/root_test.go) |
| 0008 | M6 | Respect absolute local Kustomize paths | The rules for external absolute files matched Kustomize. Access still requires `--kustomize-allow-external`. | [root_test.go](../../cmd/root_test.go) |
| 0009 | M7 | Reduce repeated package verification during simplification | With 32 Deployments and matching labels, the default layout went from 6504.1 ms to 459.4 ms. See [Issue 0009 timings](#issue-0009-timings). | [analyze_test.go](../../pkg/convert/analyze_test.go), [benchmark_test.go](../../pkg/convert/benchmark_test.go) |
| 0010 | M8 | Load optional environment files independently | Each environment file worked alone. The error for a malformed file did not show its values. | [setup_test.go](../../internal/setup/setup_test.go), [dotenv_test.go](../../cmd/dotenv_test.go) |
| 0011 | M9 | Resolve output parents before normalizing paths | For a symlink followed by `..`, the CLI wrote to the parent that the filesystem resolves. No staging output remained. | [output_test.go](../../internal/output/output_test.go) |
| 0013 | M11 | Include the MIT license in release archives | A snapshot release built six archives with valid checksums. Each `LICENSE` matched the repository file byte for byte. | Historical |
| 0014 | L1 | Follow explicitly selected input directory symlinks | The CLI followed a selected directory symlink. It skipped nested directory links. | [root_test.go](../../cmd/root_test.go), [input_link_test.go](../../cmd/input_link_test.go) |
| 0015 | L2 | Handle long resource names in per-object output | The CLI accepted a 255-byte filename and rejected a 256-byte filename. Structured output kept the full resource name. | [layout_test.go](../../pkg/convert/layout_test.go) |
| 0016 | L3 | Reject installer destinations that are directories | With a local archive, the installer rejected a directory at the executable path. A normal upgrade succeeded. | Historical |

The CLI review of issues 0003, 0004, 0005 and 0015 passed 43 checks. The final
race tests, `go vet`, lint, gosec and 24 acceptance checks also passed.

### Issue 0009 timings

The table shows the median of five interleaved runs in milliseconds. The
machine has an i7-13700K, and `GOMAXPROCS` was 4. "Before" is `af23ed7`.

| Layout | Deployments | Matching labels, before | Matching labels, after | Extra Pod label, before | Extra Pod label, after |
| --- | ---: | ---: | ---: | ---: | ---: |
| per-object (default) | 8 | 158.0 | 52.6 | 64.4 | 61.4 |
| per-object (default) | 16 | 972.1 | 138.5 | 168.7 | 183.7 |
| per-object (default) | 24 | 2963.4 | 282.5 | 347.2 | 353.6 |
| per-object (default) | 32 | 6504.1 | 459.4 | 653.4 | 627.7 |
| single | 8 | 115.9 | 40.2 | 50.8 | 59.4 |
| single | 16 | 679.8 | 112.2 | 136.3 | 135.0 |
| single | 24 | 2258.8 | 233.2 | 274.8 | 271.5 |
| single | 32 | 4912.5 | 387.3 | 447.9 | 449.7 |

The change reduces the time only for matching labels. With an extra Pod label,
the differences are between 25.7 ms faster and 15.0 ms slower.

All 16 outputs were byte-identical before and after the change. Each one
exported the defaults and a replica override correctly. A further 402
conversions with mixed labels also gave identical output.

### Repeat the checks

```bash
mise exec -- go test -race ./...
mise run acceptance
```
