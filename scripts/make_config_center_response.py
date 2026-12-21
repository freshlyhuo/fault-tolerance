#!/usr/bin/env python3
"""Generate a rec_microservice response or a two-field configuration publication."""

import argparse
import binascii
import json
import sys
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
    mode.add_argument("--unchanged", action="store_true", help="emit a zero-byte successful RPC body for matching checksums")
    mode.add_argument("--unchanged-json", action="store_true", help="emit the compatible compact_config: null JSON form")
    mode.add_argument("--unchanged-object", action="store_true", help="emit the checksum-equal empty JSON object {}")
    mode.add_argument("--compact", action="store_true", help="emit compact JSON body without a trailing newline")
    parser.add_argument("--output", type=Path, help="write output to this file instead of stdout")
    args = parser.parse_args()
    if args.unchanged:
        result = ""
    elif args.unchanged_json:
        response = {"compact_config": None}
    elif args.unchanged_object:
        response = {}
    else:
        if args.config is None:
            parser.error("config is required unless an --unchanged mode is specified")
        config_data = compact_json(args.config.read_text(encoding="utf-8"))
        if args.compact:
            result = config_data
        elif args.publication:
            response = {
                "checksum": f"{binascii.crc_hqx(config_data.encode('utf-8'), 0xFFFF):04x}",
                "config_data": config_data,
            }
        else:
            response = {
                "checksum": f"0x{binascii.crc_hqx(config_data.encode('utf-8'), 0xFFFF):04x}",
                "config_data": config_data,
            }
    if not args.compact and not args.unchanged:
        result = json.dumps(response, ensure_ascii=False, separators=(",", ":"))
    if args.output:
        args.output.write_bytes(result.encode("utf-8"))
    else:
        sys.stdout.write(result)
        if not args.compact and not args.unchanged:
            sys.stdout.write("\n")


if __name__ == "__main__":
    main()
