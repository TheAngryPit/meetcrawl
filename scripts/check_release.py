import sys
import tarfile
from pathlib import Path


def check(path):
    root = path.name.removesuffix(".tar.gz")
    expected = {root, f"{root}/meetcrawl", f"{root}/README.md", f"{root}/LICENSE"}
    with tarfile.open(path, "r:gz") as archive:
        if sorted(archive.getnames()) != sorted(expected):
            raise SystemExit(f"{path.name}: unexpected archive contents")
        for item in archive:
            if item.uname or item.gname or item.pax_headers:
                raise SystemExit(f"{path.name}: host metadata on {item.name}")
            if not (item.isdir() if item.name == root else item.isfile()):
                raise SystemExit(f"{path.name}: unexpected entry type for {item.name}")
        if not archive.getmember(f"{root}/meetcrawl").mode & 0o111:
            raise SystemExit(f"{path.name}: binary is not executable")


directory = Path(sys.argv[1])
version = sys.argv[2]
for target in ("darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64"):
    check(directory / f"meetcrawl_{version}_{target}.tar.gz")
