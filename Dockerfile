# Built by GoReleaser (dockers_v2 in .goreleaser.yaml) from the release binaries.
FROM scratch
ARG TARGETPLATFORM
COPY $TARGETPLATFORM/pandora /usr/bin/pandora
COPY LICENSE /LICENSE
USER 65532:65532
ENV HOME=/home/pandora PANDORA_VAULT=/vault.json
# Created for the user above: Pandora keeps its lock and side files in the home folder.
WORKDIR /home/pandora
ENTRYPOINT ["/usr/bin/pandora"]
