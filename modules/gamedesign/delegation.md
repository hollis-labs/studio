# Optional design consult

`game_design_delegate` requests one external opinion through Tether v2. The tool is absent unless configured at Studio startup. Only the embedded agent can call it. Outside agents, owner calls, reflexes and unnamed callers are refused.

## Operator setup

Configure a dedicated, read-only Codex design seat with enforced Tether authentication. Set `require_mode: true` on the seat so an unavailable model stops startup. Isolate the seat's workspace and restrict its tools. Studio verifies the **advertised** adapter and exact model on every call. Tether's seat listing cannot attest to the model actually running, the seat's grants or its purpose.

| Studio environment variable | Value |
| --- | --- |
| `STUDIO_DESIGN_TETHER_URL` | HTTPS origin or a literal loopback HTTP origin. No credentials, path, queries, proxy or redirects. |
| `STUDIO_DESIGN_TETHER_KEY_FILE` | Absolute path to a dedicated owner-only regular file with the bearer credential. The Tether session API requires `tether.session`, which is broader than this one seat. Keep the credential isolated. |
| `STUDIO_DESIGN_TETHER_SEAT` | Exact operator-selected seat ID. Requires one matching continuity seat, capacity one, Codex ACP, no terminal. An optional kind must be reviewer or specialist. |
| `STUDIO_DESIGN_TETHER_MODEL` | Exact model ID. No default or alias resolution. |
| `STUDIO_DESIGN_TETHER_SESSION` | Optional exact session ID for follow-up. Requires the sole session to be idle with no queue, active run, hold, pending handoff or held cards. |

Without the session setting, Studio permits a start only when the seat reports an empty session list. After launch, pin the returned session and restart Studio for subsequent consultations. A pinned call uses `start:false`. Both paths set `queue:false`. Never share the launch seat with another launcher. Tether's separate seat lookup and send operations cannot atomically guarantee an empty seat, and a competing start could route the brief into that new session.

## Review and outcome

Each call uses Surface's `LevelConfirm` approval. Review the exact `target` displayed in the tool's sole destination choice and the complete `brief`. A brief is one plain line of 1–480 Unicode characters. Keep it free of secrets and instructions to act. Only the brief goes into the turn text. No selected room, private hook, chat transcript or attachment is added. A pinned session may already have prior context.

A submission receipt identifies the seat, session, run and request. Call `game_design_result` with the submitted `run_id` to read the final advice. Pending means check again later. Studio rechecks the active seat, conversation, run and model. Only the latest turn is readable and only for receipts held by this Studio process. Restarting Studio clears them. No review decision, local edit or campaign change follows automatically. A timeout or ambiguous response may mean the turn already started. Check the dedicated seat before taking further action. Identical seat, model and brief produce the same request ID. Tether retains recent IDs per session only. Studio does not retry.

The adapter performs `GET /seats`, `POST /seats/{seat}/send` and `GET /chat/v1/conversations/{id}/history?runs=1`. Its tests use a local fake host and temporary fixture credentials. No provisioner, live agent or provider account is required.
