# Contributing to Greedster

## Building

You need Go (version in `go.mod`) and [go-task](https://taskfile.dev).

```sh
task build    # for this machine: needs CGO and OpenGL/X11 headers
task package  # Windows installer and Linux bundle in Docker, output in dist/ (one platform: task package:windows)
task check    # linters, layer check and tests
task package:android  # Android APK in Docker, signed with the author's key

# The APK with a key of your own, kept in a folder outside the repository:
task package:android:key OWN=<folder>
task package:android OWN=<folder>
```

A change is done when `task check` passes.

## Where things are written

- [AGENTS.md](../AGENTS.md): development rules, all commands, the layout of the code, and what never changes in the data format.
- [architecture.md](architecture.md): how the app is built and why, with its threats and known limits.
- [GLOSSARY.md](../GLOSSARY.md): the words used in code, comments and docs.
- [guide.md](guide.md): the guide for users.
