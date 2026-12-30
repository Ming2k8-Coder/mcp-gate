# MCP Gate Benchmark Baseline

- **Go**: `go1.27.5` (`linux/amd64`)
- **Iterations per scenario**: `5`

## Scenario Results

| Scenario | Calls | Logical Ops | Calls / 10 Ops | Req Bytes | Resp Bytes | Trunc Rate | Err Rate | P50 (µs) | P95 (µs) |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `S1_explore_naive` | 9 | 9 | 10.00 | 372 | 14187 | 0.0% | 0.0% | 244 | 5796 |
| `S1_explore_batched` | 3 | 9 | 3.33 | 393 | 10462 | 0.0% | 0.0% | 5415 | 100700 |
| `S1_explore_symbol` | 2 | 9 | 2.22 | 218 | 2695 | 0.0% | 0.0% | 2480 | 3116 |
| `S2_refactor_naive` | 6 | 6 | 10.00 | 710 | 190 | 0.0% | 0.0% | 655 | 1085 |
| `S2_refactor_batched` | 1 | 6 | 1.67 | 566 | 1134 | 0.0% | 0.0% | 1980 | 2516 |
| `S2_edit_mismatch` | 2 | 1 | 20.00 | 228 | 32 | 0.0% | 50.0% | 746 | 1279 |
| `S3_large_payload` | 3 | 3 | 10.00 | 142 | 21771 | 66.7% | 0.0% | 1440 | 4021 |
| `S4_checks_compact` | 1 | 2 | 5.00 | 134 | 43 | 0.0% | 0.0% | 162095 | 4361076 |
| `S1_search_fair_share` | 1 | 2 | 5.00 | 155 | 3939 | 0.0% | 0.0% | 5057 | 7234 |
| `S3_slices_overlap` | 1 | 3 | 3.33 | 78 | 1053 | 0.0% | 0.0% | 286 | 296 |
| `S4_checks_full` | 1 | 2 | 5.00 | 131 | 157 | 0.0% | 0.0% | 162052 | 164044 |
| `S4_checks_fail_extract` | 1 | 1 | 10.00 | 114 | 401 | 0.0% | 0.0% | 166695 | 247407 |

## S5 Protocol & Schema Overhead

- **Tools exposed in `tools/list`**: `25`
- **Total `tools/list` wire bytes**: `11982 B` (`11.70 KB`)
- **Sample `tools/call` framing**: `621 B` wire vs `502 B` raw body (`+119 B` envelope)

### Top 10 Largest Tool Schemas

| Tool | Schema Bytes |
| :--- | ---: |
| `git_commit` | 981 |
| `batch_search` | 901 |
| `apply_edits` | 855 |
| `read_slices` | 731 |
| `gh_pr` | 642 |
| `run_checks` | 633 |
| `git_worktree` | 527 |
| `ast_edit` | 526 |
| `read_file` | 504 |
| `gate_board` | 445 |
