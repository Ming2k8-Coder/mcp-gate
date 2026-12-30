# Gemini Web Reverse-Engineering Notes

Read-only findings verified live via Firefox DevTools MCP on `https://gemini.google.com` (`2026-12-29`). Contains **zero** cookies, tokens, account IDs, or personal data.

## Environment Snapshot

- Build label (`WIZ_global_data.cfb2h` / `bl`): `boq_gemini-web-uiserver_20261218.13_p0`
- `WIZ_global_data` keys present: `147` (`SNlM0e` = XSRF `at` token, `cfb2h` = `bl`, `FdrFJe` = `f.sid`)
- Document locale: `vi`

## Authentication Requirements for `batchexecute`

- Calling `POST /_/BardChatUi/data/batchexecute?rpcids=<id>` with only `__Secure-1PSID` + `__Secure-1PSIDTS` returns **`HTTP 401`**.
- Filtering cookies strictly to `domain IN ('.google.com', 'google.com', 'gemini.google.com')` (deduplicating with `gemini.google.com` preferred), fetching `SNlM0e` (`at`), and sending **`X-Same-Domain: 1`** returns **`HTTP 200`**.
- Required headers:
  - `Cookie`: scoped `.google.com` / `gemini.google.com` cookies only
  - `Origin`: `https://gemini.google.com`
  - `Referer`: `https://gemini.google.com/usage` (or `/app`)
  - `Content-Type`: `application/x-www-form-urlencoded;charset=UTF-8`
  - `X-Same-Domain`: `1`

## Verified `batchexecute` RPC Map

| RPC ID | Status | Size | Purpose |
| :--- | :---: | ---: | :--- |
| **`VxUbXb`** | `200` | ~3.9 KB | **Quota & refill timestamps.** Returns exact Unix timestamps (`[seconds, nanos]`) per bucket (e.g. Pro, Deep Research) plus exhaustion banners (`"Bạn đã đạt đến hạn mức sử dụng hiện tại"`). |
| **`otAQ7b`** | `200` | ~14.8 KB | **Model catalog.** Returns model hex IDs, display names, descriptions, capability flags, and enabled boolean. |
| **`MaZiqc`** | `200` | ~10.3 KB | **Chat list** (`f.req=[[["MaZiqc","[30,null,[0,null,1]]",null,"generic"]]]`). Returns unpinned conversations only; `[1,null,1]` returns empty. |
| **`ESY5D`** | `200` | ~5.1 KB | **Feature flags & extensions** (`CANVAS`, `EXTENSIONS`, `GEMPIX`, `IMAGEN_4`, `IMAGE_GENERATION`, `MEMORY`, `THINKING_GA`, `THINKING_LEVEL_{STANDARD,MEDIUM,EXTENDED}`). |
| **`CNgdBe`** | `200` | ~2.2 KB | **Custom Gems / Apps** (`Unlimited GAI`, `Storybook`, `Productivity planner`). |
| **`L5adhe`** | `200` | ~111 B | Returns `[2]` (compact status/tier enum). |

### Observed `VxUbXb` Shape

- Top-level array length: `9`.
- When **healthy / ready** (below quota limit), `vx[0]` is empty (`buckets = 0`).
- When **exhausted** (`100%`), `vx[0]` contains 5 quota bucket entries: `[bucketId, null, templateMsg, null, [unixSeconds, nanos]]`.
  - Observed `templateMsg`: `"Hạn mức sẽ được đặt lại vào{REFILL_TIME}"`.
- `vx[2]`: extended per-feature quota array containing `[featureId, [unixSeconds, nanos], status, templateMsg, flagList, messages?]`.
  - Feature `3` included the Deep Research exhaustion notice and exact reset time matching the `/usage` UI.
- Exact rolling/weekly **percentages** (`3%` used / `97%` remaining, `21%` weekly) are rendered via `GEMINI_WEB_GRAPHQL/executeQuery` on `/usage` and parsed by `parseGeminiUsageText` (`internal/tools/gemini_usage.go`).

### Observed Model Catalog (`otAQ7b`)

- `8c46e95b1a07cecc` — **Tự động** (*Thích ứng với nhu cầu của bạn*)
- `56fdd199312815e2` — **Helium**
- `e6fa609c3fa255c0` — **Neon**

## Additional Endpoints Observed on `/usage`

- GraphQL query: `gemini.google.com/_/BardChatUi/graphql/schemas/GEMINI_WEB_GRAPHQL/executeQuery`
- GraphQL stream: `geminiweb-pa.clients6.google.com/v1/executeGraphqlStream`
  - **Live capture (`2026-12-30`):** Modern Gemini Web chat turns on `Leader` use this WebChannel (`VER=8`) transport instead of `StreamGenerate`:
    1. `POST` handshake with `Authorization: SAPISIDHASH`, `X-Goog-AuthUser`, `X-Goog-Api-Key`, `X-Server-Token`, `x-gemini-client-experiment-token`.
    2. `GET` stream (`TYPE=xmlhttp`, `gsessionid`, `SID`, `RID=rpc`).
    3. `POST` `req0___data__` JSON containing `sessionRequest.initialRequest.sessionStart.bard.requestTemplate` with:
       - `requestedModeId` (e.g. `8c46e95b1a07cecc`)
       - `requestedModeCategory` (`MODE_CATEGORY_FLASH_LITE`)
       - `requestedThinkingLevel` (`THINKING_LEVEL_STANDARD`)
       - `conversationContinuationIdentifiers`: `{ conversationId, fpHistoryVersion }`
       - `clientTurnId`
       - **`toolMentions`** (required to keep/trigger custom MCP tools in the turn):
         ```json
         [{"toolName":"custom_mcp__<connectorHash>","isBotMention":false,"appName":"MCP Gate"}]
         ```
       - **Task / Agent conversation spawn flags** (verified live `2026-12-31`, thread `739278948b6137e3`):
         - `"isAgentChat": true`
         - `"userSelectedFeatureMode": "FEATURE_MODE_REMY"`
         - `"identifiers": {}` (for a brand-new conversation)
       - `interactionMode`: `"BARD_INTERACTION_MODE_CLASSIC"`
       - **`botguardResponse`** + `botguardSalt` (anti-bot attestation token — key requirement for pure-Go parity)
    4. **Prompt dispatch (`ofs=1`):** sends a GraphQL subscription `start` frame with `operationName: "graphqlSubscriptionChatTransportSubscription"`, `persistedQueryId: "2/WlDwdNFhy/DgMRKj1eT1RjHBBNKQqOyl7NHSLhXlbuU="`, and `variablesJson`:
       - `input.request`: same `requestTemplate` fields + `query.text` + `isAgentChat: true` + `userSelectedFeatureMode: "FEATURE_MODE_REMY"`
       - `input.clientTurnId`: matches `clientTurnId` from `ofs=0`
       - `isAgentDirectMessage: false`, `includeClientMutatingOps: false`, `includeTurnDebugInfo: false`, `includeDebugResponseProtos: false`
       - **Follow-up turns** (`2026-12-31`, `c_739278948b6137e3`): replace `"identifiers": {}` with `"conversationContinuationIdentifiers": {"conversationId": "c_<id>"}` (`fpHistoryVersion` not required; `toolMentions` not required again after initial spawn).
    5. `POST` disconnect: `{"sessionRequest":{"disconnect":{"reason":"USER_INITIATED_DISCONNECT"}}}`.
- Realtime push channel: `signaler-pa.clients6.google.com/punctual/multi-watch/channel`
- Custom MCP OAuth linking: `accountlinking-pa.clients6.google.com/$rpc/google.internal.identity.accountlinking.v1.AccountLinkingService/FinishOAuth`
  - Redirect query params observed: `custom_mcp_action=auth_complete`, `gal_service_id=user_bound_custom-mcp-...`, `canonical_resource_uri=<mcp-url>`

## Native Routes Useful for Swarm Orchestration

- `/app` — chat workspace & pinned agent threads (URL format identical to normal chats; distinguished in sidebar by `push_pin` icon + naming convention `Leader`, `be-1`, `fe-1`, `qa-1`)
- `/usage` — 5-hour rolling & 7-day weekly quota view
- `/scheduled` — native scheduled tasks
- `/notebooks/view` & `/notebook/<uuid>` — shared context notebooks
- `/library` — media/artifact library
- `/customize/connectors` — custom MCP connector settings

## Tool Permission Prompt & Thinking Block DOM Selectors

Observed on an active MCP tool call prompt:

- Blocker header: `DIV` matching `/cho phép gemini sử dụng\s+([^?\n]+)/i` or `/allow gemini to use\s+([^?\n]+)/i`
- Action buttons (`BUTTON`):
  - `"Không cho phép"`
  - `"Cho phép một lần"`
  - `"Luôn cho phép"` / `"Always allow"`
- Note: Clicking the `"Luôn cho phép"` button triggers an internal RPC approval callback and is **not** equivalent to sending plain text via `StreamGenerate`.

Observed on collapsible thinking/status blocks (`Leader`, `/app/9ca34848a82a95da`):

- Collapsible header rendered as a `<button>` ending with `keyboard_arrow_down` wrapped in nested `<div>` containers (e.g. `"Xác nhận cổng MCP hiện chưa kết nối được. keyboard_arrow_down"`).
- During initial load before full thread hydration, only 14 shell custom tags are present (including `<chat-loading-animation>`), so DOM probes should wait for `model-response` / `message-content` or inspect collapsible `<button>` headers directly.
- Thinking steps share the exact selector `button[aria-expanded]` with `keyboard_arrow_down` / `keyboard_arrow_up` text (outside the sidebar).
- Thinking steps container: **`[data-testid="spark-thinking-steps-window"]`**.
- Individual ticker entries inside that container use **`[data-testid="spark-thinking-step"]`** with **`data-step-type`** discriminating:
  - **`data-step-type="THOUGHT"`** — human-readable thought/status summary `<span>` (e.g. `"Xây dựng các thành phần giao diện trên nhánh làm việc"`).
  - **`data-step-type="TOOL_CALL"`** (`data-enter-animation="enter-ticker"`) — MCP tool calls formatted as `custom_mcp__<connectorHash>:<tool_name>`.
- Live streaming state is indicated by an active `BUTTON` with text `stop`.
- Clicking **`"Luôn cho phép"`** resumed streaming immediately (`hasStop: true`) **without firing a new distinct `batchexecute` RPC** — instead, verified live (`2026-12-30`, thread `cb9a60411bb56073`, model `56fdd199312815e2` / **Helium**), clicking it triggers a **new `executeGraphqlStream` WebChannel session** 21ms later (`POST` handshake → `GET` stream → `POST` `count=2`, ~9.8 KB) to submit the approval and resume the turn:
  1. `18:28:11.837` — Initial turn opens `executeGraphqlStream` (`count=2`, ~10.1 KB) → `THOUGHT` / `TOOL_CALL`.
  2. `18:28:31.427` — Server pauses turn & closes stream (`USER_INITIATED_DISCONNECT`); `hasStop: false`, `"Luôn cho phép"` visible.
  3. `18:28:33.504` — User clicks `"Luôn cho phép"` → `18:28:33.525` new `executeGraphqlStream` opens → `hasStop: true` and reasoning resumes (`THOUGHT`).

## Next Integration Targets in `mcp-gate`

- Switch `internal/tools/gemini_usage_fetch.go` from `MaZiqc` to **`VxUbXb`** to read exact `refillTs` timestamps (issue `#9`).
- Expose model IDs from `otAQ7b` in `spawnGeminiAgent` (issue `#10`).
