### Changed

- The three-box banner, the breadcrumb line and the status bar are now one
  header line: where you are, how many sessions need you, are working or
  are done, how many are open, today's tokens and the 5-hour and 7-day rate
  limits as bars with the time until they reset. On a narrow window the
  header drops the reset times, today's tokens, the bars and the words, in
  that order. The lists get the eight or more rows the banner took.
- Every footer comes from one description of the keys and fits the window:
  when it is too long the least useful keys leave first and `[?] help`
  stays. Keys that close windows or delete something are drawn in red. The
  lists now show `[a] files`, `[b] boards` and `[v] read`.
- The help card (`?`) lists every key by where it works, then every
  command, in as many columns as the window takes; `j`/`k`, `g`/`G` and the
  page keys scroll it when it does not fit.
- The panel with the focus, the project list or the activity panel, has a
  border in the accent colour. The activity panel's title no longer repeats
  the counts of the header.
