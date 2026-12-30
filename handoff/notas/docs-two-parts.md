[decision/docs-two-parts] rev:2 2026-12-30
Decision (Carlos, 2026-12-29/30): visual repo documentation is split in two parts.
1) Repo docs: generated for the whole repository, token cost paid once. Must open WITHOUT tu-agent, because tu-agent is local/excluded in many repos while the docs are for everyone.
2) Change docs: tied to the change or feature about to be written. Reads the generated repo docs and produces a separate document that does NOT live with the repo docs.
Language: the generated docs must be in English (content and interface), even when the conversation is in Spanish.
Tests: only show whether covering tests exist for the function; never run the suite (tests on main are assumed to pass).
Pilot: Carlos suggested tu-agent itself.
Why: readers of the docs are not tu-agent users; running suites is slow.
Alternatives rejected: a viewer that needs `tu-agent docs serve`; a "tests that execute this line" count.
Out of scope for now: history of change docs.
Status: direction agreed, implementation not approved yet. Visual reference: C:/code/wiki-demo/esencial.html (Spanish mockup).
