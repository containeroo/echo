#!/usr/bin/env python3
"""Generate and install verified PostgreSQL migration baselines."""
from __future__ import annotations

import argparse
from contextlib import contextmanager
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time

BASELINE_MARKER = "-- echo:replaces-through="
IMAGE = os.environ.get("BASELINE_POSTGRES_IMAGE", "postgres:19")


class BaselineError(Exception):
    """An unsafe migration or baseline."""


def baseline_replaces_through(sql: str) -> int:
    """Read the unique baseline header marker."""
    values = []
    for line in sql.splitlines():
        if line.startswith(BASELINE_MARKER):
            values.append(line.removeprefix(BASELINE_MARKER))
        if line.strip() and not line.startswith("--"):
            break
    if len(values) != 1 or not values[0].isascii() or not values[0].isdigit():
        raise BaselineError("Invalid baseline marker")
    return int(values[0])


def migrations_in(directory: Path) -> list[tuple[int, Path]]:
    """Discover and validate the migration lineage."""
    migrations = []
    for path in directory.glob("*.sql"):
        prefix, _, suffix = path.stem.partition("_")
        if not prefix.isascii() or not prefix.isdigit() or not suffix or not path.is_file() or path.is_symlink():
            raise BaselineError(f"Invalid migration: {path}")
        migrations.append((int(prefix), path))
    migrations.sort()
    if not migrations:
        raise BaselineError("No migrations found")
    first = migrations[0][0]
    if first < 1:
        raise BaselineError("Invalid first migration version")
    for index, (version, path) in enumerate(migrations):
        if version != first + index:
            raise BaselineError(f"Nonconsecutive migration: {path}")
        if path.name.endswith("_baseline.sql") and version != 1:
            if index or baseline_replaces_through(path.read_text()) != version - 1:
                raise BaselineError(f"Invalid baseline: {path}")
    if first != 1 and not migrations[0][1].name.endswith("_baseline.sql"):
        raise BaselineError("Migration lineage must start with a baseline")
    return migrations


def expected_baseline(migrations: list[tuple[int, Path]]) -> tuple[int, str]:
    """Choose the next revision only when there are migrations to consolidate."""
    version, path = migrations[-1]
    if len(migrations) == 1 and path.name.endswith("_baseline.sql"):
        raise BaselineError("No newer migrations to consolidate")
    return version, f"{version + 1:04d}_baseline.sql"


def run(*args: str, sql: str | None = None) -> str:
    """Run a PostgreSQL or Docker command and capture its output."""
    return subprocess.run(args, input=sql, text=True, check=True, stdout=subprocess.PIPE).stdout


@contextmanager
def postgres():
    """Start a disposable PostgreSQL instance without publishing ports."""
    container = run("docker", "run", "--rm", "-d", "-e",
                    "POSTGRES_PASSWORD=baseline", IMAGE).strip()
    try:
        for _ in range(60):
            result = subprocess.run(["docker", "exec", container, "pg_isready",
                                    "-h", "127.0.0.1", "-U", "postgres"], stdout=subprocess.DEVNULL)
            if result.returncode == 0:
                break
            time.sleep(1)
        else:
            raise BaselineError("PostgreSQL did not become ready")
        yield container
    finally:
        subprocess.run(["docker", "rm", "-f", container],
                       stdout=subprocess.DEVNULL, check=False)


def psql(container: str, database: str, sql: str) -> None:
    """Execute SQL atomically, stopping on the first error."""
    run("docker", "exec", "-i", container, "psql", "-X", "-U", "postgres",
        "-d", database, "-v", "ON_ERROR_STOP=1", "--single-transaction", sql=sql)


def compile_migrations(container: str, migrations: list[tuple[int, Path]]) -> None:
    """Apply the source migrations to an empty database."""
    run("docker", "exec", container, "createdb", "-U", "postgres", "original")
    psql(container, "original", "\n".join(path.read_text()
         for _, path in migrations))


def snapshot(container: str, database: str, schema: str) -> str:
    """Export schema, seed rows and sequence state without session metadata."""
    # The initial maintenance schedule is relative to installation time.
    psql(container, database,
         f"UPDATE {schema}.maintenance_status SET next_run = '2000-01-01 00:00:00+00' WHERE singleton;")
    dump = run("docker", "exec", container, "pg_dump", "-U", "postgres", "-d", database,
               "--schema=" + schema, "--no-owner", "--no-privileges", "--inserts", "--quote-all-identifiers")
    lines = []
    for line in dump.splitlines():
        if line.startswith(("\\restrict ", "\\unrestrict ", "--", "SET ", "SELECT pg_catalog.set_config('search_path',")):
            continue
        if line.startswith((f'CREATE SCHEMA "{schema}";', f'COMMENT ON SCHEMA "{schema}" IS ')):
            continue
        lines.append(line.replace(f'"{schema}".',
                     "").replace(f"{schema}.", ""))
    return "\n".join(lines).strip() + "\n"


def render_baseline(snapshot_sql: str, version: int) -> str:
    """Render SQL suitable for the application's transaction and search path."""
    return ("-- Consolidated PostgreSQL schema and seed data.\n"
            f"{BASELINE_MARKER}{version}\n\n"
            "SET LOCAL check_function_bodies = off;\n" + snapshot_sql
            + "UPDATE maintenance_status SET next_run = DEFAULT WHERE singleton;\n"
            "SET LOCAL check_function_bodies = on;\n")


def validate_baseline(container: str, sql: str, original: str) -> None:
    """Verify the baseline in both the default and an isolated schema."""
    for database, schema in (("verified", "public"), ("isolated", "baseline_check")):
        run("docker", "exec", container, "createdb", "-U", "postgres", database)
        prefix = "" if schema == "public" else f"CREATE SCHEMA {schema}; SET LOCAL search_path TO {schema};\n"
        psql(container, database, prefix + sql)
        if snapshot(container, database, schema) != original:
            raise BaselineError(
                f"Baseline differs from source migrations in {schema}")


def separate_directories(migrations: Path, generated: Path) -> None:
    """Keep generated files outside the migration tree."""
    if migrations == generated or migrations in generated.parents:
        raise BaselineError("Generated directory must be outside migrations")


def merge(migrations_dir: Path, output_dir: Path) -> None:
    """Generate a candidate without modifying existing migrations."""
    separate_directories(migrations_dir, output_dir)
    migrations = migrations_in(migrations_dir)
    version, name = expected_baseline(migrations)
    with postgres() as container:
        compile_migrations(container, migrations)
        original = snapshot(container, "original", "public")
        sql = render_baseline(original, version)
        validate_baseline(container, sql, original)
    output_dir.mkdir(parents=True, exist_ok=True)
    target = output_dir / name
    with tempfile.NamedTemporaryFile(mode="w", dir=output_dir, delete=False) as candidate:
        candidate.write(sql)
        staged = Path(candidate.name)
    try:
        staged.chmod(0o644)
        staged.replace(target)
        for old in output_dir.glob("*_baseline.sql"):
            if old != target:
                old.unlink()
    finally:
        staged.unlink(missing_ok=True)
    print(f"Validated baseline: {target}")


def cleanup(migrations_dir: Path, generated_dir: Path) -> None:
    """Revalidate and install a candidate, preserving originals on failure."""
    separate_directories(migrations_dir, generated_dir)
    migrations = migrations_in(migrations_dir)
    version, name = expected_baseline(migrations)
    generated = list(generated_dir.glob("*_baseline.sql"))
    if len(generated) != 1 or generated[0].name != name or generated[0].is_symlink():
        raise BaselineError(
            f"Expected exactly one generated baseline named {name}")
    sql = generated[0].read_text()
    if baseline_replaces_through(sql) != version:
        raise BaselineError("Stale baseline marker")
    with postgres() as container:
        compile_migrations(container, migrations)
        original = snapshot(container, "original", "public")
        validate_baseline(container, sql, original)
    backup = Path(tempfile.mkdtemp(
        prefix=".baseline-backup-", dir=migrations_dir))
    staged = backup / name
    staged.write_text(sql)
    moved = []
    try:
        for _, path in migrations:
            path.replace(backup / path.name)
            moved.append(path)
        staged.replace(migrations_dir / name)
    except BaseException:
        for path in moved:
            (backup / path.name).replace(path)
        raise
    else:
        shutil.rmtree(backup)
        generated[0].unlink()
    print(f"Replaced {len(migrations)} migrations with {name}")


def main() -> None:
    """Parse merge and cleanup commands."""
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for command, option in (("merge", "--output-dir"), ("cleanup", "--generated-dir")):
        sub = commands.add_parser(command)
        sub.add_argument("--migrations", type=Path, required=True)
        sub.add_argument(option, type=Path, required=True)
    args = parser.parse_args()
    try:
        if args.command == "merge":
            merge(args.migrations.resolve(strict=True),
                  args.output_dir.resolve())
        else:
            cleanup(args.migrations.resolve(strict=True),
                    args.generated_dir.resolve(strict=True))
    except (BaselineError, OSError, subprocess.CalledProcessError) as error:
        parser.exit(1, f"Migration baseline error: {error}\n")


if __name__ == "__main__":
    main()
