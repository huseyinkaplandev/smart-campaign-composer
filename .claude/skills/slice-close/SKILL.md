---
name: slice-close
description: Close one slice or slice part. Runs make verify, mutation-checks tests that passed first time, runs the reviewer on this part's diff only, records lessons, marks the part done, and makes one commit after the user approves the diff. Use at the end of a slice session; pass the slice or part id (for example "D3 1b").
---

Close the slice or part named in the arguments. Follow the steps in order.

1. Run `make verify` and get it green. On red, fix the cause; do not work around the Stop hook.
2. If any new test passed on its first run against existing code, break the code on purpose with a few mutations. For each mutation check that a test fails, then restore the code and confirm with `git diff` that only the intended changes remain. Record each mutation and the test that caught it in `docs/lessons.md` or the slice's plan file. A mutation no test catches is a finding: report it to the user.
3. Read `<base>` from the `Base: <sha>` line that `slice-start` wrote in this part's section of the plan file. If the line is missing or `git cat-file -e <sha>^{commit}` fails, stop and ask the user; do not guess a base. Run the `reviewer` agent on this part only. Put in the prompt: the slice id, `git diff <base>` and the changed file list. New untracked files appear in `git status --short`; list them so the reviewer reads them in full.
4. Show the reviewer's findings to the user unchanged. Fix only the findings the user accepts, then get `make verify` green again.
5. Write every error that surfaced in this part into `docs/lessons.md` under the slice heading, in Turkish, one `- ` line each: what happened, why, and `Önlem:` (test > `make verify` check > hook > `CLAUDE.md` rule). A line without `Önlem:` turns `make verify` red. If the only prevention is a rule, end the line with `Kural, test edilemez.`
6. In the plan file, mark the part done only now: the reviewer has run, accepted findings are fixed and `make verify` is green. In the same place write what the next part must know. When the whole slice is done, update its status in `docs/plan.md`.
7. Show the diff to the user and wait for approval. Then make one commit: stage explicit paths (never `git add .` or `-A`), concise imperative message, no `Co-Authored-By`, no "Generated with" footer, no AI author. Never push.
8. End with a short Turkish summary. State plainly what was not tried or not verified.

If an assumption or a limit does not hold at any step, stop and show the options.
