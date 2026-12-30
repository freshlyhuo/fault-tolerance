#!/usr/bin/env python3
"""Verify an ECSC image's manifest, hashes, runtime settings and rootfs payload."""

import argparse
import hashlib
import json
from pathlib import Path
import tarfile


def digest(stream):
    result = hashlib.sha256()
    for chunk in iter(lambda: stream.read(1024 * 1024), b""):
        result.update(chunk)
    return result.hexdigest()


def require(condition, message):
    if not condition:
        raise ValueError(message)


def verify(image, bundle, tag):
    require(image.suffix == ".tar", "image suffix must be .tar")
    runtime = json.loads((bundle / "config.json").read_text())
    # r: deliberately rejects gzip input renamed to .tar.
    with tarfile.open(image, "r:") as outer:
        manifest = json.load(outer.extractfile("manifest.json"))
        require(isinstance(manifest, list) and len(manifest) == 1, "expected one image")
        entry = manifest[0]
        require(entry["RepoTags"] == [tag], "unexpected image name or tag")
        config_bytes = outer.extractfile(entry["Config"]).read()
        config = json.loads(config_bytes)
        require(entry["Config"] == hashlib.sha256(config_bytes).hexdigest() + ".json", "config digest mismatch")
        require(config["os"] == "sylixos" and config["architecture"] == "arm64", "expected sylixos/arm64 image")
        require(config["config"]["Entrypoint"] == runtime["process"]["args"], "entrypoint changed")
        require(config["config"]["Env"] == runtime["process"]["env"], "environment changed")
        labels = config["config"]["Labels"]
        require(labels["hostname"] == runtime["hostname"], "hostname changed")
        for i, mount in enumerate(runtime["mounts"]):
            for key in ("destination", "source"):
                require(labels[f"mounts.{i}.{key}"] == mount[key], "mount changed")
            require(labels[f"mounts.{i}.options"] == mount["options"][0], "mount permissions changed")
        for i, device in enumerate(runtime["sylixos"]["devices"]):
            for key in ("path", "access"):
                require(labels[f"sylixos.devices.{i}.{key}"] == device[key], "device permissions changed")
        layers = entry["Layers"]
        require(len(layers) == 1, "expected one rootfs layer")
        layer_hash = digest(outer.extractfile(layers[0]))
        require(layers[0] == layer_hash + "/layer.tar", "layer digest mismatch")
        require(config["rootfs"]["diff_ids"] == ["sha256:" + layer_hash], "rootfs digest mismatch")
        repository, version = tag.rsplit(":", 1)
        require(json.load(outer.extractfile("repositories"))[repository][version] == layer_hash, "repository digest mismatch")
        with tarfile.open(fileobj=outer.extractfile(layers[0]), mode="r:") as layer:
            members = {member.name.rstrip("/"): member for member in layer.getmembers()}
            for source in (bundle / "rootfs").rglob("*"):
                name = source.relative_to(bundle).as_posix()
                require(name in members, "rootfs entry missing: " + name)
                member = members[name]
                if source.is_symlink():
                    require(member.issym() and member.linkname == str(source.readlink()), "symlink changed: " + name)
                elif source.is_file():
                    require(member.isfile(), "expected file: " + name)
                    with source.open("rb") as stream:
                        require(digest(layer.extractfile(member)) == digest(stream), "file changed: " + name)
                    require(member.mode & 0o111 == source.stat().st_mode & 0o111, "execute permissions changed: " + name)
                else:
                    require(member.isdir(), "expected directory: " + name)
    print(f"[verified] {image.name}: {tag}, sylixos/arm64, manifest/config/rootfs digests and bundle files")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("image", type=Path)
    parser.add_argument("--bundle", type=Path, required=True)
    parser.add_argument("--tag", required=True)
    args = parser.parse_args()
    verify(args.image, args.bundle, args.tag)
