# Builds the Windows installer on Linux (task package:windows). WiX runs only on Windows; wixl from msitools reads the same .wxs.
# Pinned by digest like the fyne-cross images in packaging/Taskfile.yml, because the installer is a release artifact.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
RUN apt-get update && apt-get install -y --no-install-recommends wixl msitools unzip imagemagick \
    && rm -rf /var/lib/apt/lists/*
