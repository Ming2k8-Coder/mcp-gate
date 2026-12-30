# MCP Gate Benchmark Baseline

- **Go**: `go1.27.5` (`linux/amd64`)
- **Iterations per scenario**: `5`

## Scenario Results

| Scenario | Calls | Logical Ops | Calls / 10 Ops | Req Bytes | Resp Bytes | Trunc Rate | Err Rate | P50 (µs) | P95 (µs) |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `S1_explore_naive` | 9 | 9 | 10.00 | 372 | 14187 | 0.0% | 0.0% | 293 | 7218 |
| `S1_explore_batched` | 3 | 9 | 3.33 | 393 | 10462 | 0.0% | 0.0% | 6219 | 11405 |
| `S1_explore_symbol` | 2 | 9 | 2.22 | 218 | 2695 | 0.0% | 0.0% | 2884 | 5320 |
| `S2_refactor_naive` | 6 | 6 | 10.00 | 710 | 190 | 0.0% | 0.0% | 765 | 1132 |
| `S2_refactor_batched` | 1 | 6 | 1.67 | 566 | 1134 | 0.0% | 0.0% | 2128 | 2255 |
| `S2_edit_mismatch` | 2 | 1 | 20.00 | 228 | 32 | 0.0% | 50.0% | 809 | 1229 |
| `S3_large_payload` | 3 | 3 | 10.00 | 142 | 21771 | 66.7% | 0.0% | 1225 | 4356 |
| `S4_checks_compact` | 1 | 2 | 5.00 | 134 | 43 | 0.0% | 0.0% | 248673 | 364045 |
| `S1_search_fair_share` | 1 | 2 | 5.00 | 155 | 3939 | 0.0% | 0.0% | 5275 | 5678 |
| `S3_slices_overlap` | 1 | 3 | 3.33 | 78 | 1053 | 0.0% | 0.0% | 319 | 376 |
| `S4_checks_full` | 1 | 2 | 5.00 | 131 | 157 | 0.0% | 0.0% | 310223 | 3659508 |
| `S4_checks_fail_extract` | 1 | 1 | 10.00 | 114 | 401 | 0.0% | 0.0% | 162296 | 168167 |

## S5 Protocol & Schema Overhead

- **Tools exposed in `tools/list`**: `25`
- **Total `tools/list` wire bytes**: `11844 B` (`11.57 KB`)
- **Sample `tools/call` framing**: `621 B` wire vs `502 B` raw body (`+119 B` envelope)

### Top 10 Largest Tool Schemas

| Tool | Schema Bytes |
| :--- | ---: |
| `batch_search` | 901 |
| `git_commit` | 901 |
| `apply_edits` | 855 |
| `read_slices` | 711 |
| `gh_pr` | 642 |
| `run_checks` | 633 |
| `git_worktree` | 527 |
| `ast_edit` | 526 |
| `read_file` | 466 |
| `gate_board` | 445 |
