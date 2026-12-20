"""Extract bounded English word lists from the pinned Datafaker source archive."""
import hashlib
import json
from pathlib import Path
import re
import sys
import zipfile

import yaml


HERE = Path(__file__).parent
SHA256 = "f7301148ce90b9fbd92b6593fefbaa3ae85c79f6f328a1c3bf241dc392ad81d8"


def read_data(source):
    if hashlib.sha256(source.read_bytes()).hexdigest() != SHA256:
        raise ValueError("expected datafaker-2.5.3-sources.jar")
    data = {}
    with zipfile.ZipFile(source) as archive:
        for name in archive.namelist():
            if not re.fullmatch(r"en/[^/]+\.ya?ml", name):
                continue
            # Keep dates, numbers, yes/no and similar values as text.
            obj = yaml.load(archive.read(name).decode("utf-8"), Loader=yaml.BaseLoader)
            for group, values in obj["en"]["faker"].items():
                # Some files share a namespace, e.g. games and creature.
                if group in data:
                    data[group].update(values)
                else:
                    data[group] = values
    return data


def collect(node, parts):
    if not parts:
        if not isinstance(node, list):
            raise ValueError(f"expected a list, found {type(node)}")
        yield from node
    elif isinstance(node, dict):
        first, *rest = parts
        for key, value in node.items():
            if first in (key, "*"):
                yield from collect(value, rest)


def sample(values):
    clean = set()
    for value in values:
        text = " ".join(value.split())
        if text and len(text) <= 200 and "#{" not in text and "{{" not in text:
            clean.add(text)
    # Stable sample independent of file ordering, Python version and hash seed.
    return sorted(clean, key=lambda s: hashlib.sha256(s.encode()).digest())[:80]


def main(source):
    data = read_data(source)
    rows = []
    for line in (HERE / "sources.tsv").read_text(encoding="utf-8").splitlines():
        key, path = line.split("\t")
        values = sample(collect(data, path.split(".")))
        if not values:
            raise ValueError(f"no data for {key} at {path}")
        rows.append(f"  {json.dumps(key)}: {json.dumps(values, ensure_ascii=False)}")
    (HERE / "en.json").write_text("{\n" + ",\n".join(rows) + "\n}\n",
                                  encoding="utf-8", newline="\n")


if __name__ == "__main__":
    main(Path(sys.argv[1]))
