# Safety

The panel runs as root on somebody's machine.

- Tests must never call a destructive function (`Delete`, `Rename`, `Signal`, `services.Do`, `updates.Upgrade`, power actions) with a real path, PID or unit. Put the decision into a pure function such as `protected` or `validate` and test that. Tests that delete use `t.TempDir()`.
- Validate every value from a request before it reaches a command, and pass `--` before positional arguments where the tool supports it.
- Anything that loses data or can cut the connection asks for confirmation in the interface.
- On a real Pi, test in a temporary data directory bound to 127.0.0.1. Do not touch the owner's containers, packages or GPIO pins.
