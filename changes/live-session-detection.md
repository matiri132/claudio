### Fixed

- A running session is now told apart from the others in its folder by the
  session id its `claude` process reports, instead of by recent activity.
  Before, resuming an older session while a newer one in the same folder was
  closed marked the closed one as open, and Enter on it warned that it had
  been opened outside claudio.
