import hashlib
import importlib.util
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT_PATH = Path(__file__).resolve().parent.parent / "scripts" / "homelab_test_offload.py"
spec = importlib.util.spec_from_file_location("homelab_test_offload", SCRIPT_PATH)
mod = importlib.util.module_from_spec(spec)
assert spec and spec.loader
sys.modules[spec.name] = mod
spec.loader.exec_module(mod)


def sha256_bytes(b: bytes) -> str:
    return hashlib.sha256(b).hexdigest()


class ManifestFreezeTests(unittest.TestCase):
    def test_no_manifest_returns_none(self):
        with tempfile.TemporaryDirectory() as td:
            res = mod.verify_acceptance_manifests(Path(td))
            self.assertEqual(res.status, "none")

    def test_valid_manifest_verifies(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            acc = root / "tests" / "acceptance" / "change-1"
            acc.mkdir(parents=True)
            f1 = acc / "test_ok.py"
            content = b"def test_a(): assert 1 == 1\n"
            f1.write_bytes(content)
            (acc / "MANIFEST.sha256").write_text(f"{sha256_bytes(content)}  test_ok.py\n")

            res = mod.verify_acceptance_manifests(root)
            self.assertEqual(res.status, "verified")
            self.assertEqual(res.checked_files, 1)
            self.assertEqual(res.errors, [])

    def test_tampered_file_fails_closed_unfrozen(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            acc = root / "tests" / "acceptance" / "change-1"
            acc.mkdir(parents=True)
            f1 = acc / "test_ok.py"
            orig = b"def test_a(): assert 1 == 1\n"
            f1.write_bytes(orig)
            (acc / "MANIFEST.sha256").write_text(f"{sha256_bytes(orig)}  test_ok.py\n")
            # Developer modifies the acceptance test!
            f1.write_bytes(b"def test_a(): assert True\n")

            res = mod.verify_acceptance_manifests(root)
            self.assertEqual(res.status, "mismatch")
            self.assertTrue(any("hash mismatch" in e for e in res.errors))

    def test_extra_unlisted_test_file_fails_closed(self):
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            acc = root / "tests" / "acceptance" / "change-1"
            acc.mkdir(parents=True)
            f1 = acc / "test_ok.py"
            orig = b"def test_a(): assert 1 == 1\n"
            f1.write_bytes(orig)
            (acc / "MANIFEST.sha256").write_text(f"{sha256_bytes(orig)}  test_ok.py\n")
            (acc / "test_sneaky.py").write_bytes(b"def test_bypass(): pass\n")

            res = mod.verify_acceptance_manifests(root)
            self.assertEqual(res.status, "mismatch")
            self.assertTrue(any("unexpected unfrozen" in e for e in res.errors))


class ParserAndFaultAttributionTests(unittest.TestCase):
    def test_junit_pass_and_rerun_flaky(self):
        xml_ok = """<testsuite tests="3" failures="0" skipped="1">
          <testcase classname="t" name="test_one"/>
          <testcase classname="t" name="test_two"><rerunFailure message="timeout"/></testcase>
          <testcase classname="t" name="test_skip"><skipped/></testcase>
        </testsuite>"""
        parsed = mod.parse_junit_xml(xml_ok)
        res = mod.classify_results(parsed, 0, "", manifest_status="verified")
        self.assertEqual(res.passed, 2)
        self.assertEqual(res.skipped, 1)
        self.assertEqual(res.reruns, 1)
        self.assertEqual(res.category, "flaky")

    def test_contract_error_classified_as_contract(self):
        xml_fail = """<testsuite tests="1" failures="1">
          <testcase classname="t" name="test_schema"><failure message="ContractError: missing field"/></testcase>
        </testsuite>"""
        parsed = mod.parse_junit_xml(xml_fail)
        res = mod.classify_results(parsed, 1, "ContractError: missing field", manifest_status="verified")
        self.assertEqual(res.failed, 1)
        self.assertEqual(res.category, "contract")

    def test_env_error_classified_as_env(self):
        parsed = mod.parse_pytest_text_output("ERROR collecting test_x.py")
        res = mod.classify_results(parsed, 2, "ModuleNotFoundError: No module named 'pydantic'")
        self.assertEqual(res.category, "env")

    def test_product_assertion_classified_as_product(self):
        go_out = "\n".join([
            '{"Action":"pass","Package":"pkg/a","Test":"TestOne"}',
            '{"Action":"fail","Package":"pkg/a","Test":"TestTwo"}',
            '{"Action":"skip","Package":"pkg/a","Test":"TestThree"}',
        ])
        parsed = mod.parse_go_test_json(go_out)
        res = mod.classify_results(parsed, 1, "--- FAIL: TestTwo")
        self.assertEqual((res.passed, res.failed, res.skipped), (1, 1, 1))
        self.assertEqual(res.category, "product")

    def test_node_test_parser_and_arch_contract(self):
        node_out = """✔ ARCH01: ok\n✖ ARCH09: giant component\nℹ pass 22\nℹ fail 1\nℹ skipped 0\n"""
        parsed = mod.parse_node_test_output(node_out)
        res = mod.classify_results(parsed, 1, node_out)
        self.assertEqual((res.passed, res.failed), (22, 1))
        self.assertEqual(res.category, "contract")

    def test_cargo_test_parser(self):
        cargo_out = "test foo::bar ... ok\ntest result: ok. 264 passed; 0 failed; 2 ignored; 0 measured;\n"
        parsed = mod.parse_cargo_test_output(cargo_out)
        res = mod.classify_results(parsed, 0, cargo_out)
        self.assertEqual((res.passed, res.failed, res.skipped, res.category), (264, 0, 2, "pass"))


if __name__ == "__main__":
    unittest.main()
