### Added

- Desktop notifications, while claudio is open, when a session starts
  waiting for a permission or an answer and when it finishes its turn.
  They need the status hooks (`claudio hooks install`) and `notify-send`.
  `[notify] enabled = false` turns them off; `[notify] command = [...]`
  uses another notifier.
