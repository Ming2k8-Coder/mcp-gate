# MCP Gate Benchmark Baseline

- **Go**: `go1.27.5` (`linux/amd64`)
- **Iterations per scenario**: `5`

## Scenario Results

| Scenario | Calls | Logical Ops | Calls / 10 Ops | Req Bytes | Resp Bytes | Trunc Rate | Err Rate | P50 (µs) | P95 (µs) |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `S1_explore_naive` | 9 | 9 | 10.00 | 252 | 15708 | 0.0% | 0.0% | 77 | 4938 |
| `S1_explore_batched` | 3 | 9 | 3.33 | 393 | 10690 | 0.0% | 0.0% | 241 | 5300 |
| `S2_refactor_naive` | 6 | 6 | 10.00 | 560 | 112 | 0.0% | 0.0% | 69 | 96 |
| `S2_refactor_batched` | 1 | 6 | 1.67 | 566 | 1748 | 0.0% | 0.0% | 257 | 287 |
| `S2_edit_mismatch` | 2 | 1 | 20.00 | 178 | 19 | 0.0% | 50.0% | 59 | 75 |
| `S3_large_payload` | 3 | 3 | 10.00 | 142 | 58897 | 66.7% | 0.0% | 350 | 3167 |
| `S4_checks_compact` | 1 | 2 | 5.00 | 134 | 43 | 0.0% | 0.0% | 160266 | 204195 |
| `S4_checks_full` | 1 | 2 | 5.00 | 131 | 157 | 0.0% | 0.0% | 151635 | 178988 |

## S5 Protocol & Schema Overhead

- **Tools exposed in `tools/list`**: `31`
- **Total `tools/list` wire bytes**: `18993 B` (`18.55 KB`)
- **Sample `tools/call` framing**: `710 B` wire vs `591 B` raw body (`+119 B` envelope)

### Top 10 Largest Tool Schemas

| Tool | Schema Bytes |
| :--- | ---: |
| `git_commit` | 1937 |
| `git_split_commit` | 1584 |
| `apply_edits` | 1089 |
| `batch_search` | 996 |
| `git_commit_context` | 959 |
| `read_slices` | 805 |
| `run_checks` | 749 |
| `read_skill` | 632 |
| `list_skills` | 583 |
| `probe_tools` | 576 |
