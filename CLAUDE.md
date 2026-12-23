# Writing docs
- Before writing a line, ask: will the next session use this to do the job? If not, leave it out.
- Write facts, constraints and goals. Leave out conversation history, rejected options and how a decision was reached.
- Give a reason only when it changes how someone would do the work.
- Say each thing once. When updating a doc, replace or delete old text instead of adding to it.
- Don't present an idea or an experiment as the required approach. Leave room for a better one.

# Working
- Read docs/IDEA.md before planning or making a product decision.
- Do what was asked. List other work worth doing at the end and leave it alone.
- Choose the simplest design that meets the goal. Ask before adding a dependency.
- `scripts/check` runs all checks and must pass before handover; `scripts/check --fix` formats first. CI runs the same script.
- Every package.json needs `format`, `lint`, `check` and `test` scripts that exit when done. In the Svelte one, `lint` runs Prettier and eslint-plugin-svelte, and `check` runs svelte-check. Use npm and commit the lockfile.
- After creating a PR, run the `code-review` and `security-review` skills on it before handing it over.
- Check review findings against the code before fixing them. Say which you rejected and why.
- One reviewable change per branch. The owner merges.
- When handing over Go code, explain choices that would surprise a C# developer.
