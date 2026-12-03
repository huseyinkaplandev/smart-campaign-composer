---
name: slice-start
description: Start one slice or slice part. Reads the minimum context, writes only types and signatures, has test-writer write failing tests without seeing the implementation, then turns them green. Use at the beginning of a slice session; pass the slice or part id (for example "D3 1b").
---

Start the slice or part named in the arguments. Follow the steps in order.

1. Read only `CLAUDE.md`, `docs/lessons.md`, the slice's row in `docs/plan.md` and the slice's plan file (for example `docs/d3-plan.md`). Read any other file only when a step needs it.
2. If the part's section of the plan file already has a `Base:` line, keep it unchanged and go to step 3. Otherwise run `git status --short`; if the tree is not clean, stop and ask. Run `git rev-parse HEAD` and write its output in the part's section of the plan file as one line: `Base: <sha>`. `slice-close` diffs against it.
3. Write only types and function signatures. Every body returns `errors.New("not implemented")` or a zero value. The package must compile (`go vet` on the package).
4. Call the `test-writer` agent. Give it: the new signatures, the signatures of the existing helpers it should reuse, and the behavior list from the plan file. Do not paste or point to implementation bodies. A security gate test is requested only when the plan says so. If the agent is "not found", follow the agent-file rule in `CLAUDE.md`.
5. Run `go vet` and the targeted `go test` for the package. Every new test must fail with an assertion failure.
   - Compile error, panic or setup error: send the output to `test-writer`, then run again. It proves nothing about behavior.
   - A test that passes against the stubs proves nothing, usually because the stub's `not implemented` error satisfies an error check. Tighten it with `test-writer` or tell the user; do not keep it silently.
   - Show the user the red run: test names and the first assertion line of each.
6. Write the implementation until the targeted tests are green. Run only targeted `go test`; the full `make verify` is the Stop hook's job. Never loosen, skip or delete a test; if a test looks wrong, ask the user.
7. If an assumption or a limit in the plan does not hold, stop and show the options. Do not continue on a guess.
