import hashlib
import importlib.util
import json
import os
import re
from pathlib import Path
import subprocess
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("board_overlay", Path(__file__).with_name("generate.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class OverlayTest(unittest.TestCase):
    def test_board_overlay_preserves_toolchain_and_removes_feature_reads(self):
        goroot = Path(subprocess.check_output([os.getenv("GO_BIN", "go"), "env", "GOROOT"], text=True).strip())
        with tempfile.TemporaryDirectory() as directory:
            manifest = module.generate(goroot, Path(directory))
            mapping = json.loads(manifest.read_text())["Replace"]
            self.assertEqual(len(mapping), 4)
            metadata = json.loads((Path(directory) / "adaptation.json").read_text())
            for relative, digest in metadata["source_sha256"].items():
                self.assertEqual(hashlib.sha256((goroot / relative).read_bytes()).hexdigest(), digest)
            malloc = Path(mapping[str(goroot / "src/runtime/malloc.go")]).read_text()
            self.assertIn("- 3*goos.IsSylixos*goarch.IsArm64", malloc)
            cpu = Path(mapping[str(goroot / "src/internal/cpu/cpu_arm64_sylixos.go")]).read_text()
            self.assertIn("func osInit() {}", cpu)
            asm = Path(mapping[str(goroot / "src/internal/cpu/cpu_arm64.s")]).read_text()
            self.assertNotRegex(asm, r"MRS\s+(?:ID_AA64ISAR0_EL1|ID_AA64PFR0_EL1|MIDR_EL1)")
            self.assertEqual(metadata["heap_address_bits"], 45)
            syscall = Path(mapping[str(goroot / "src/syscall/zsyscall_sylixos.go")]).read_text()
            self.assertIn("file_read_eof", metadata)
            self.check_file_read_results(syscall, Path(directory))

    def check_file_read_results(self, source, directory):
        # Run the result handling extracted from the actual generated overlay
        # against EOF with errno, real failures and positive reads on the host.
        functions = []
        for name in ("read", "pread"):
            body = re.search(rf"(?ms)^func {name}\([^\n]*\) \(n int, err error\) \{{\n.*?^\}}", source).group()
            result = body[body.index("\tn = int(r0)"):]
            functions.append(f"func {name}Result(r0 int, e1 syscall.Errno) (n int, err error) {{\n" + result)
        fixture = '''package compat
import (
    "errors"
    "syscall"
    "testing"
)
const ENOTCONN = syscall.ENOTCONN
func errnoErr(e syscall.Errno) error { return e }
''' + "\n".join(functions) + '''
func TestReadResults(t *testing.T) {
    for name, decode := range map[string]func(int, syscall.Errno) (int, error){"read":readResult, "pread":preadResult} {
        for _, tc := range []struct{result int; errno syscall.Errno; want error}{
            {0, syscall.ENOSYS, nil},
            {0, syscall.EIO, nil},
            {0, 0, nil},
            {16, syscall.ENOSYS, nil},
            {-1, syscall.ENOSYS, syscall.ENOSYS},
            {-1, syscall.EIO, syscall.EIO},
            {-1, syscall.EAGAIN, syscall.EAGAIN},
        } {
            n, err := decode(tc.result, tc.errno)
            if n != tc.result || !errors.Is(err, tc.want) {
                t.Fatalf("%s(%d, %v) = %d, %v; want error %v", name, tc.result, tc.errno, n, err, tc.want)
            }
        }
    }
}
'''
        test = directory / "compat_test.go"
        test.write_text(fixture)
        result = subprocess.run([os.getenv("GO_BIN", "go"), "test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_unknown_toolchain_version_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "VERSION").write_text("go1.26.0\n")
            with self.assertRaisesRegex(ValueError, "requires reviewed Go 1.25.0"):
                module.generate(root, root / "overlay")


if __name__ == "__main__":
    unittest.main()
