import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(new URL("./local-db", import.meta.url));

test("failed sandbox startup reports the PostgreSQL diagnostic before cleanup", () => {
  const root = mkdtempSync(join(tmpdir(), "quill-db-test-"));
  try {
    const state = join(root, "sandbox");
    const shim = (name, body) =>
      writeFileSync(join(root, name), "#!/bin/sh\nset -eu\n" + body, { mode: 0o755 });
    shim("initdb", 'printf "%s\\n" "${2%/data}" > "$TEST_STATE"\nmkdir -p "$2"\n');
    shim("pg_ctl", [
      'if [ "$3" = "-l" ]; then',
      '  printf "FATAL: test socket setup failed\\n" > "$4"',
      '  printf "Examine the log output.\\n" >&2',
      '  exit 7',
      'fi',
      'exit 0',
    ].join("\n") + "\n");
    shim("createdb", 'echo "createdb must not run" >&2\nexit 91\n');
    const result = spawnSync(
      "bash",
      [script, "sh", "-c", "echo application-must-not-run"],
      {
        env: { ...process.env, PATH: root + ":" + process.env.PATH, QUILL_DATABASE_URL: "", TEST_STATE: state },
        encoding: "utf8", timeout: 5000,
      },
    );
    assert.ifError(result.error);
    assert.equal(result.status, 7);
    assert.equal(existsSync(readFileSync(state, "utf8").trim()), false);
    assert.doesNotMatch(result.stdout + result.stderr, /application-must-not-run|createdb must not run/);
    assert.match(result.stderr, /FATAL: test socket setup failed/);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("missing command is a usage error even with an existing database URL", () => {
  const result = spawnSync("bash", [script], {
    env: { ...process.env, QUILL_DATABASE_URL: "postgres://unused.invalid/db" },
    encoding: "utf8", timeout: 5000,
  });
  assert.ifError(result.error);
  assert.equal(result.status, 2);
  assert.match(result.stderr, /Usage: local-db COMMAND/);
  assert.equal(result.stdout, "");
});
