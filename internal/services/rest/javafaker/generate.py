"""Build the OpenAPI x-faker data from the pinned DiUS/java-faker source ZIP."""
from hashlib import sha256
import json
from pathlib import Path
import re
import sys
from zipfile import ZipFile

import yaml


HERE = Path(__file__).parent
SHA256 = "0a916a57ff26127fd9b486aebaf3d010981ca0ac2c3e4336b4599203c1e03e37"
REFERENCE = re.compile(r"#\{([a-zA-Z_][\w.-]*)\}")


def flatten(node, path, rows):
    if isinstance(node, dict):
        for name, child in node.items():
            flatten(child, [*path, name], rows)
        return
    key = ".".join(path)
    if key in rows:
        raise ValueError(f"duplicate data for {key}")
    rows[key] = node if isinstance(node, list) else [node]


def expand_plate(pattern):
    # Resolve the local range syntax once. No user-supplied regex is evaluated.
    pattern = pattern.replace("#{4}", "####")
    match = re.search(r"\[(.)-(.)\]", pattern)
    if not match:
        return [pattern]
    return [pattern[:match.start()] + chr(i) + pattern[match.end():]
            for i in range(ord(match[1]), ord(match[2]) + 1)]


def ref(key, name):
    if key.startswith("compass."):
        group = name.removesuffix("_abbreviation").removesuffix("_azimuth")
        field = name[len(group) + 1:] or "word"
        return "compass." + group.replace("_", "-") + "." + field
    if name == "zip_code":
        return "address.postcode"
    if name in ("call_number", "call_squadron"):
        return "star_wars." + name + "s"
    if "." in name:
        return name.lower()
    return key.rsplit(".", 1)[0] + "." + name


def convert(rows):
    # The upstream UAE entry is empty. IDNumber delegates to a Java method.
    rows["address.country_by_name.united_arab_emirates"] = ["AE"]
    rows["id_number.valid"] = ["#{id_number.ssn_valid}"]
    groups = {}
    for key in ("company.bs", "company.buzzwords"):
        groups[key] = rows.pop(key)
    for key in ("lorem.multibyte", "nation.flag"):
        rows[key] = [bytes(map(int, seq)).decode("utf-8") for seq in rows[key]]
    for key, values in rows.items():
        if key.startswith("vehicle.license_plate_by_state."):
            values = [p for mask in values for p in expand_plate(mask)]
        rows[key] = [REFERENCE.sub(lambda m: "#{" + ref(key, m[1]) + "}", text)
                     for text in values if text != ""]
    return groups


def check(rows, key, chain=()):
    if key == "id_number.ssn_valid":
        return
    if key in chain or len(chain) > 8 or not rows[key]:
        raise ValueError(f"invalid reference chain {chain} -> {key}")
    for value in rows[key]:
        for name in REFERENCE.findall(value):
            check(rows, name, (*chain, key))


def main(source):
    if sha256(source.read_bytes()).hexdigest() != SHA256:
        raise ValueError("expected the pinned java-faker source ZIP")
    rows = {}
    with ZipFile(source) as archive:
        root = archive.namelist()[0]
        for path in archive.namelist():
            if path.startswith(root + "src/main/resources/en/") and path.endswith(".yml"):
                text = archive.read(path).decode("utf-8").replace("\t", " ")
                # Preserve decimal strings, yes/no, dates, etc. as text.
                data = yaml.load(text, Loader=yaml.BaseLoader)
                flatten(data["en"]["faker"], [], rows)
        (HERE / "LICENSE").write_bytes(archive.read(root + "LICENSE"))
    groups = convert(rows)
    for key in rows:
        check(rows, key)
    # A line per key keeps updates to individual dictionaries reviewable.
    for filename, data in (("en.json", rows), ("phrases.json", groups)):
        lines = [f"  {json.dumps(k)}: {json.dumps(v, ensure_ascii=False)}"
                 for k, v in sorted(data.items())]
        (HERE / filename).write_text("{\n" + ",\n".join(lines) + "\n}\n",
                                     encoding="utf-8", newline="\n")


if __name__ == "__main__":
    main(Path(sys.argv[1]))
