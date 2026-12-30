#!/usr/bin/env python3
"""Generate a Go 1.25.0 SylixOS/ARM64 board overlay without changing GOROOT."""
import argparse
import hashlib
import json
from pathlib import Path
import re


def generate(goroot: Path, output: Path) -> Path:
    version = (goroot / "VERSION").read_text().splitlines()[0]
    if version != "go1.25.0":
        raise ValueError(f"overlay requires reviewed Go 1.25.0 sources, got {version}")
    malloc_path = goroot / "src/runtime/malloc.go"
    cpu_path = goroot / "src/internal/cpu/cpu_arm64_sylixos.go"
    asm_path = goroot / "src/internal/cpu/cpu_arm64.s"
    syscall_path = goroot / "src/syscall/zsyscall_sylixos.go"
    malloc = malloc_path.read_text()
    pattern = r"(?m)^(\s*heapAddrBits = .+\*48 .+)$"
    if len(re.findall(pattern, malloc)) != 1 or "const IsSylixos = 1" not in (goroot / "src/internal/goos/zgoos_sylixos.go").read_text():
        raise ValueError("unrecognized heapAddrBits definition or missing SylixOS target")
    patched_malloc = re.sub(pattern, r"\1 - 3*goos.IsSylixos*goarch.IsArm64", malloc)
    cpu = cpu_path.read_text()
    if "func osInit()" not in cpu or "getisar0()" not in cpu or "getpfr0()" not in cpu:
        raise ValueError("unrecognized SylixOS ARM64 CPU initialization; review toolchain first")
    patched_cpu = '''//go:build sylixos && arm64

package cpu

// This board traps EL1 feature-register reads from user mode.
// Leave optional CPU features disabled; GOARM64=v8.0 supplies baseline code.
func osInit() {}
'''
    asm = asm_path.read_text()
    patched_asm, replacements = re.subn(r"(?m)^\s*MRS\s+(?:ID_AA64ISAR0_EL1|ID_AA64PFR0_EL1|MIDR_EL1),\s*R0\s*$", "\tMOVD\t$0, R0", asm)
    if replacements != 3:
        raise ValueError("unrecognized ARM64 feature-register assembly; expected three reads")
    # read/pread return zero at EOF. Some board libc paths leave errno set even
    # when returning EOF; the generated wrappers must only use it on failure.
    syscall = syscall_path.read_text()
    patched_syscall = syscall
    for name in ("read", "pread"):
        pattern = rf"(?ms)^func {name}\([^\n]*\) \(n int, err error\) \{{\n.*?^\}}"
        matches = list(re.finditer(pattern, patched_syscall))
        if len(matches) != 1 or matches[0].group().count("if n <= 0 && e1 != 0") != 1:
            raise ValueError(f"unrecognized SylixOS {name} wrapper; review EOF handling first")
        match = matches[0]
        replacement = match.group().replace("if n <= 0 && e1 != 0", "if n < 0 && e1 != 0")
        patched_syscall = patched_syscall[:match.start()] + replacement + patched_syscall[match.end():]
    output.mkdir(parents=True, exist_ok=True)
    mapping = {}
    sources = {}
    for source, name, content in [
        (malloc_path, "malloc.go", patched_malloc),
        (cpu_path, "cpu_arm64_sylixos.go", patched_cpu),
        (asm_path, "cpu_arm64.s", patched_asm),
        (syscall_path, "zsyscall_sylixos.go", patched_syscall),
    ]:
        dest = (output / name).resolve()
        dest.write_text(content)
        mapping[str(source.resolve())] = str(dest)
        sources[str(source.relative_to(goroot))] = hashlib.sha256(source.read_bytes()).hexdigest()
    manifest = output / "overlay.json"
    manifest.write_text(json.dumps({"Replace": mapping}, indent=2) + "\n")
    (output / "adaptation.json").write_text(json.dumps({
        "go_version": version,
        "target": "sylixos/arm64",
        "goarm64": "v8.0",
        "heap_address_bits": 45,
        "heap_address_requirement": "all Go heap addresses must be below 2^45",
        "file_read_eof": "read/pread consult errno only for negative return values",
        "source_sha256": sources,
        "validation": "build only; board startup, long-running and memory-pressure tests required",
    }, indent=2) + "\n")
    return manifest


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--goroot", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    print(generate(args.goroot.resolve(), args.output.resolve()))
