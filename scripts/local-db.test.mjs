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

test("sandbox port is explicit and independent of the caller's PGPORT", () => {
  const root = mkdtempSync(join(tmpdir(), "quill-db-port-test-"));
  try {
    const shim = (name, body) =>
      writeFileSync(join(root, name), "#!/bin/sh\nset -eu\n" + body, { mode: 0o755 });
    shim("initdb", 'mkdir -p "$2"\n');
    shim("pg_ctl", 'if [ "$3" = "-l" ]; then printf "%s\\n" "$*" > "$TEST_SERVER"; fi\n');
    shim("createdb", 'printf "%s\\n" "$*" > "$TEST_CLIENT"\n');
    const server = join(root, "server");
    const client = join(root, "client");
    const result = spawnSync("bash", [script, "sh", "-c", 'printf "%s\\n" "$QUILL_DATABASE_URL"'], {
      env: {...process.env, PATH: root + ":" + process.env.PATH, QUILL_DATABASE_URL: "",
        PGPORT: "65000", TEST_SERVER: server, TEST_CLIENT: client},
      encoding: "utf8", timeout: 5000,
    });
    assert.ifError(result.error);
    assert.equal(result.status, 0);
    assert.match(readFileSync(server, "utf8"), /-c port=5432(?: |$)/);
    assert.match(readFileSync(client, "utf8"), /-p 5432(?: |$)/);
    assert.match(result.stdout, /(?:^| )port=5432(?: |$)/m);
  } finally {
    rmSync(root, {recursive: true, force: true});
  }
});
