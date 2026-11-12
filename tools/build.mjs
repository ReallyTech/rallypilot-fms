// Builds the web UI, then release executables for every supported platform,
// then the Windows package: a folder and zip that run by double-clicking.
// Usage: node tools/build.mjs [--skip-web]
import { execFileSync, execSync } from "node:child_process";
import { copyFileSync, cpSync, existsSync, mkdirSync, rmSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const targets = [
  { goos: "windows", goarch: "amd64", suffix: ".exe" },
  { goos: "linux", goarch: "amd64", suffix: "" },
  { goos: "linux", goarch: "arm64", suffix: "" },
];

function run(command, args, env = {}) {
  execFileSync(command, args, {
    cwd: root,
    stdio: "inherit",
    env: { ...process.env, ...env },
  });
}

// npm is a .cmd script on Windows, which only runs through a shell.
function npm(args) {
  execSync(`npm ${args}`, { cwd: root, stdio: "inherit" });
}

function version() {
  try {
    return execFileSync("git", ["describe", "--tags", "--always", "--dirty"], {
      cwd: root,
      stdio: ["ignore", "pipe", "ignore"],
    })
      .toString()
      .trim();
  } catch {
    return "dev"; // No commits yet, or building outside a git checkout.
  }
}

if (!process.argv.includes("--skip-web")) {
  npm("ci --prefix web");
  npm("run build --prefix web");
}

const outDir = join(root, "build");
mkdirSync(outDir, { recursive: true });
const buildVersion = version();
const ldflags = `-s -w -X main.version=${buildVersion}`;

for (const { goos, goarch, suffix } of targets) {
  const output = join(outDir, `rallypilot-${goos}-${goarch}${suffix}`);
  console.log(`building ${output}`);
  run("go", ["build", "-trimpath", `-ldflags=${ldflags}`, "-o", output, "."], {
    GOOS: goos,
    GOARCH: goarch,
    CGO_ENABLED: "0",
  });
}

packageWindows();

/**
 * Lays out the Windows package as an operator unpacks it: the executable, the
 * guide, and the per-event media folder. Media is not in git, so the folder
 * holds whatever this checkout has; data/ is created on first start.
 */
function packageWindows() {
  const name = `rallypilot-fms-windows-${buildVersion}`;
  const folder = join(outDir, name);
  rmSync(folder, { recursive: true, force: true });
  mkdirSync(join(folder, "static"), { recursive: true });
  copyFileSync(join(outDir, "rallypilot-windows-amd64.exe"), join(folder, "rallypilot.exe"));
  copyFileSync(join(root, "deploy", "windows", "README.txt"), join(folder, "使用說明.txt"));
  const media = join(root, "static");
  if (existsSync(media)) {
    cpSync(media, join(folder, "static"), { recursive: true });
  } else {
    console.warn("no static/ folder here; the package has an empty one for event media");
  }

  const zip = join(outDir, `${name}.zip`);
  rmSync(zip, { force: true });
  // Windows' tar writes zip files with -a; elsewhere the zip tool does.
  if (process.platform === "win32") {
    // Name Windows' own tar: from Git Bash, a bare "tar" finds GNU tar, which reads
    // "D:" in the path as a remote host and cannot write zip files.
    const windowsTar = join(process.env.SystemRoot ?? "C:\\Windows", "System32", "tar.exe");
    // Without hdrcharset it stores names such as 使用說明.txt in the system code page
    // (Big5 on Traditional Chinese Windows), unreadable on any other language.
    run(windowsTar, ["--options", "zip:hdrcharset=UTF-8", "-a", "-c", "-f", zip, "-C", outDir, name]);
  } else {
    // Python's zipfile marks non-ASCII names such as 使用說明.txt as UTF-8, so they
    // unpack correctly on any Windows language; the zip tool may not.
    execFileSync("python3", ["-m", "zipfile", "-c", zip, name], { cwd: outDir, stdio: "inherit" });
  }
  console.log(`packaged ${zip}`);
}
