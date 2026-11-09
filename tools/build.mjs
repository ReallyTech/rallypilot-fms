// Builds the web UI, then release executables for every supported platform.
// Usage: node tools/build.mjs [--skip-web]
import { execFileSync, execSync } from "node:child_process";
import { mkdirSync } from "node:fs";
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
const ldflags = `-s -w -X main.version=${version()}`;

for (const { goos, goarch, suffix } of targets) {
  const output = join(outDir, `rallypilot-${goos}-${goarch}${suffix}`);
  console.log(`building ${output}`);
  run("go", ["build", "-trimpath", `-ldflags=${ldflags}`, "-o", output, "."], {
    GOOS: goos,
    GOARCH: goarch,
    CGO_ENABLED: "0",
  });
}
