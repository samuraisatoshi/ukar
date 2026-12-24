// scripts/install-service.test.js — tests resolveBinaryPath's package-layout
// resolution (CD-INSTALLER-AUTOSTART-SERVICE-DEFAULT). It used to only check
// dist/ukar-core(-new) or a bare UKARDir/ukar-core (a dev-checkout layout) —
// never bin/ukar-core(.exe), which is where every real packaged install
// (zip/tar.gz/npm, packaging/package.sh) actually ships the binary. Without
// this fix, selecting the background-service step by default (which this
// card also does) would make that step fail on every real install.
//
// Run: node scripts/install-service.test.js
// Imports a COPY of install-service.js placed inside a constructed temp
// package layout — PROJECT_ROOT inside the script resolves relative to its
// own file path, so the copy must actually live under <root>/scripts/ for
// the resolution to be realistic. main() is guarded to the real CLI
// entrypoint (see install-service.js), so importing it here has no side
// effects — it never touches launchd/systemd/Task Scheduler.
import assert from "node:assert";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

let n = 0;
function test(name, fn) {
  fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}

function makePackageLayout(binName) {
  // realpathSync: on macOS os.tmpdir() returns /var/... which is itself a
  // symlink to /private/var/...; the script resolves paths fully (via
  // node:path/node:url), so comparisons need the same normalization.
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "ukar-install-service-")));
  fs.mkdirSync(path.join(root, "scripts"), { recursive: true });
  fs.mkdirSync(path.join(root, "bin"), { recursive: true });
  fs.copyFileSync(
    path.join(__dirname, "install-service.js"),
    path.join(root, "scripts", "install-service.js"),
  );
  fs.writeFileSync(path.join(root, "bin", binName), "#!/bin/sh\n");
  fs.chmodSync(path.join(root, "bin", binName), 0o755);
  return root;
}

async function loadModule(root) {
  return import(
    `${path.join(root, "scripts", "install-service.js")}?t=${Date.now()}`
  );
}

await (async () => {
  {
    const root = makePackageLayout("ukar-core");
    const { resolveBinaryPath, macosGeneratePlist, linuxGenerateUnit } = await loadModule(root);
    test("resolves bin/ukar-core in a real package layout", () => {
      const got = resolveBinaryPath();
      assert.strictEqual(got, path.join(root, "bin", "ukar-core"));
    });
    test("sets WorkingDirectory in macOS launchd plist", () => {
      const plist = macosGeneratePlist(path.join(root, "bin", "ukar-core"), { UKAR_ADDR: "127.0.0.1:6583" });
      assert.ok(plist.includes(`<key>WorkingDirectory</key>\n\t<string>${root}</string>`));
    });
    test("sets WorkingDirectory in Linux systemd unit", () => {
      const unit = linuxGenerateUnit(path.join(root, "bin", "ukar-core"), { UKAR_ADDR: "127.0.0.1:6583" });
      assert.ok(unit.includes(`WorkingDirectory=${root}`));
    });
  }

  {
    const root = makePackageLayout("ukar-core.exe");
    const { resolveBinaryPath } = await loadModule(root);
    test("resolves bin/ukar-core.exe on Windows", () => {
      const orig = Object.getOwnPropertyDescriptor(process, "platform");
      Object.defineProperty(process, "platform", { value: "win32" });
      try {
        const got = resolveBinaryPath();
        assert.strictEqual(got, path.join(root, "bin", "ukar-core.exe"));
      } finally {
        Object.defineProperty(process, "platform", orig);
      }
    });
  }

  {
    const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "ukar-install-service-empty-")));
    fs.mkdirSync(path.join(root, "scripts"), { recursive: true });
    fs.copyFileSync(
      path.join(__dirname, "install-service.js"),
      path.join(root, "scripts", "install-service.js"),
    );
    const { resolveBinaryPath } = await loadModule(root);
    test("throws a clear error when no binary exists anywhere", () => {
      assert.throws(() => resolveBinaryPath(), /not found/i);
    });
  }

  console.log(`\n${n} test(s) passed`);
})();
