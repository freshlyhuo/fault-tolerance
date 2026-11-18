import hashlib
import importlib.util
import json
import os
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
            self.assertEqual(len(mapping), 3)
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

    def test_unknown_toolchain_version_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "VERSION").write_text("go1.26.0\n")
            with self.assertRaisesRegex(ValueError, "requires reviewed Go 1.25.0"):
                module.generate(root, root / "overlay")


if __name__ == "__main__":
    unittest.main()
