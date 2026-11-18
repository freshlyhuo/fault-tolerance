#!/usr/bin/env python3
"""Generate a rec_microservice response or a two-field configuration publication."""

import argparse
import binascii
import json
from pathlib import Path


def compact_json(text):
    """Remove whitespace outside JSON strings without rewriting numbers or escapes."""
    json.loads(text)  # Validate before producing a message.
    output = []
    quoted = False
    escaped = False
    for char in text:
        if quoted:
            output.append(char)
            if escaped:
                escaped = False
            elif char == "\\":
                escaped = True
            elif char == '"':
                quoted = False
        elif char == '"':
            quoted = True
            output.append(char)
        elif char not in " \t\r\n":
            output.append(char)
    return "".join(output)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("config", type=Path, nargs="?", help="configuration JSON file")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--publication", action="store_true", help="emit checksum/config_data")
    mode.add_argument("--unchanged", action="store_true", help="emit compact_config: null")
    args = parser.parse_args()
    if args.unchanged:
        response = {"compact_config": None}
    else:
        if args.config is None:
            parser.error("config is required unless --unchanged is specified")
        config_data = compact_json(args.config.read_text(encoding="utf-8"))
        if args.publication:
            response = {
                "checksum": f"{binascii.crc_hqx(config_data.encode('utf-8'), 0xFFFF):04X}",
                "config_data": config_data,
            }
        else:
            response = {"compact_config": config_data}
    print(json.dumps(response, ensure_ascii=False))


if __name__ == "__main__":
    main()
