# HMS

Multi-tenant hospital software. Go (Chi) + PostgreSQL (RLS) + Redis/Asynq + React (Vite, TS).
Modular monolith. Platform console first, then hospital app. `demo/` is the design to copy.

**Mode: BUILDING** (user said start, 2026-12-11). One step at a time; see `docs/STATUS.md`,
which also says if auto mode is on.

## Start of a session
1. Read `docs/STATUS.md`: current step and what to read for it.
2. Start with the listed sections. If they are unclear, conflict, or involve login, money, stock, patient data or data isolation, read the full related docs. Never guess to save tokens. Ask before reading all docs.

## Finding things
- `grep -i <word> docs/INDEX.md docs/INDEX-demo.md` → which file and section, with size in KB.
- `tools/map sec i17 "bill builder"` prints one doc section; `tools/map sec i17` lists them.
- `tools/map demo platform tenant` prints one demo block.
- After editing docs: `tools/map index`.

## One step at a time
1. **Before:** list gaps that block the step. Ask the user, with a recommended answer. Don't guess on money, security, patient data or anything hard to undo; pick sensible defaults for the rest and report them.
2. **Build** only this step, in full: no stubs or TODOs counted as done.
3. **Check:** `make check` must pass (see Testing).
4. **Update** `docs/STATUS.md` and tick the step's "Done when".
5. **Stop and report**, then wait. The step is done only when the user says their manual test passed:
   - **Done:** what works now, 5 lines at most
   - **Auto checks:** passed / failed counts, and what they can't cover
   - **You test:** at most 8 numbered actions, each with URL, what to do, what should happen
   - **Gaps:** each with a proposed fix, or "none"
   - **Next:** the next step in one line

## Auto mode
Only when the user asks ("auto", "keep going"); "stop" ends it. `docs/STATUS.md` records on/off. It replaces "stop and report, then wait" and the clear/compact suggestion:
1. Build the step in full and get `make check` green. A step that isn't green never counts as built.
2. Save to `docs/STATUS.md` (step "built, not user-tested") and `docs/DEFERRED.md`: the user's manual test, small gaps, small decisions taken. Then start the next step without waiting.
3. Claude can't run `/compact`; it happens by itself when the conversation is full. So keep both files current *during* a step: after a compact, they are all there is. Then re-read them and go on.
4. **Small** (log, go on): easy to undo before launch, or the docs already recommend an answer.
5. **Big** (stop, ask with a recommendation): no recommended answer and it touches money, security, patient data or isolation; hard to undo; docs conflict; needs an account, cost or purchase; browser automation; "When stuck". First finish whatever doesn't depend on it.
6. Report one line per step; a full report only on stopping. Auto mode allows no commits, pushes or deploys.

## Context: suggest clear or compact
After the user approves a step, first save to `docs/STATUS.md` anything the next step needs (decisions, open gaps, known bugs). Then end the message with one suggestion and its reason:
- **`/clear`** (default): the next step doesn't need this conversation.
- **`/compact <what to keep>`**: the next step continues this one (02a→02b, 08a→08b, 17a→17b), or a long step is unfinished. Write the full command to paste.
- **Neither**: a bug or question is still open, or the conversation is short.

Never suggest `/clear` while something important exists only in the chat.

## Testing
- **No Playwright or any browser automation or screenshots.** If it becomes a must, stop and ask, saying why and roughly what it costs.
- **Claude:** `make check` = Go tests that call the real API against a real test Postgres (a full user journey per step, plus refusals: wrong role, wrong hospital, bad input), Vitest for frontend logic, type-check, lint, build. All steps' tests run every time; output is one line per part, failures only.
- **Every form, CRUD API and input field** follows `docs/14-module-architecture.md` §2.1: validation, role, isolation and double-submit tests.
- **User:** look, clicks, mobile, dark mode, camera, print.
- A bug the user reports gets an automatic test where one can catch it.

## When stuck
After **2 failed fixes for the same problem**, stop. No third try. Show: the error, what was tried
and why it failed, 2–3 options, and the recommended one. Wait. Never weaken or skip a test to pass.

## Architecture rules (full: `docs/14-module-architecture.md` §2)
- A module never queries another module's tables. Use its Go interface, or an outbox event.
- Every tenant table has `tenant_id` and an RLS policy. Tenant data only through `db.InTenant`.
- Every route declares its permission. Every sensitive action is audited.
- Money and stock come from ledgers. Issued bills and signed records are never edited.
- Never put patient data, secrets or tokens in logs, the platform console or test fixtures.

## Keep token use low, never quality
- Search first, then read only the lines needed. Demo files reach 175 KB: use `tools/map`.
- Don't re-read a file just edited. Edit in place; don't rewrite whole files.
- Quiet commands: show failures only, pipe long output through `tail`.
- Reuse the component kit and existing helpers before writing new ones.
- Short replies: no code dumps, no repeating the plan.
- Never cut to save tokens: tests, validation, error handling, security, accessibility.

## Code
- Comments: only for a *why* the code can't show. No section banners or doc comments on obvious code.
- Commit only when the user asks.
