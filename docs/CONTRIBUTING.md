# Contributing to Greedster

## Building

You need Go (version in `go.mod`) and [go-task](https://taskfile.dev).

```sh
task build    # for this machine: needs CGO and OpenGL/X11 headers
task package  # Windows installer and Linux bundle in Docker, output in dist/ (one platform: task package:windows)
task package:android  # Android APK in Docker, signed with the key of this repository's family; to use your own, make it
                      # with task package:android:key OWN=<folder> and add OWN=<folder> here too
task check    # linters, layer check and tests
```

A change is done when `task check` passes.

## Where things are written

- [AGENTS.md](../AGENTS.md): development rules, all commands, the layout of the code, and what never changes in the data format.
- [architecture.md](architecture.md): how the app is built and why, with its threats and known limits.
- [GLOSSARY.md](../GLOSSARY.md): the words used in code, comments and docs.
- [guide.md](guide.md): the guide for users.
