#!/usr/bin/env python3
import sys
import tarfile
from pathlib import Path

root = Path(sys.argv[1])
archives = sorted(root.glob("*.tar.gz"))
if len(archives) != 4:
    raise SystemExit(f"expected four release archives, found {len(archives)}")

for archive in archives:
    folder = archive.name.removesuffix(".tar.gz")
    binary = f"{folder}/meetcrawl"
    expected = {folder, f"{folder}/LICENSE", f"{folder}/README.md", binary}
    with tarfile.open(archive, "r:gz") as package:
        members = package.getmembers()
    xattr_headers = sorted(
        (member.name, key)
        for member in members
        for key in member.pax_headers
        if ".xattr." in key.lower()
    )
    if xattr_headers:
        raise SystemExit(f"{archive.name} has extended-attribute headers: {xattr_headers}")
    by_name = {member.name: member for member in members}
    if len(members) != len(expected) or by_name.keys() != expected:
        raise SystemExit(f"{archive.name} has unexpected contents: {sorted(by_name)}")
    if not by_name[folder].isdir() or not all(
        by_name[name].isfile() for name in expected - {folder}
    ):
        raise SystemExit(f"{archive.name} has invalid file types")
    if not by_name[binary].mode & 0o111:
        raise SystemExit(f"{archive.name} contains a non-executable binary")
