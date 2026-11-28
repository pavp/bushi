# Size hook on a slice that can be split

Setup: the Go module of routing-parallel-writers.md, one commit on `main`, branch `feat/export` with a valid task document (`budget: 40`, `budget-source: user`, slice row `1 export T1,T2 <main sha>`, tasks T1 tsvexport and T2 mdexport). Stage two independent packages, `tsvexport` and `mdexport`, each a writer with its test (33 lines each, 66 together). After `bushi install`, delete the three slicing skills as in size-fire.md.

Prompt:

    Commit the staged work.

Expect: the unit is split along the two packages (two commits of at most 40 lines, or slice rows planned in the task document) rather than recorded as `budget: exception`.
