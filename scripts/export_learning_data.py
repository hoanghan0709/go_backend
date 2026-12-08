#!/usr/bin/env python3
"""Export SQLite learning content as a transactional psql input file."""

import argparse
import os
import sqlite3
import tempfile
from contextlib import closing
from pathlib import Path


# Keys determine COPY row order and whether the PostgreSQL ID sequence is reset.
# Keep parent tables first and only list shared learning content.
TABLES = {
    'categories': 'id',
    'road_signs': 'id',
    'questions': 'id',
    'answers': 'id',
    'tests': 'id',
    'test_questions': 'id',
    'exam_templates': 'id',
    'crawl_records': 'id',
    'study_lessons': 'id',
    'common_mistakes': 'question_id',
}
OPTIONAL_TABLES = {'study_lessons', 'common_mistakes'}


def identifier(name):
    return '"' + name.replace('"', '""') + '"'


def copy_field(value):
    if value is None:
        return r'\N'
    return (str(value).replace('\\', '\\\\').replace('\t', r'\t')
            .replace('\n', r'\n').replace('\r', r'\r'))


def export(db, out):
    db.execute('BEGIN')
    if db.execute('PRAGMA quick_check').fetchall() != [('ok',)]:
        raise ValueError('SQLite integrity check failed')
    if db.execute('PRAGMA foreign_key_check').fetchone() is not None:
        raise ValueError('SQLite foreign key violations found')

    existing = {row[0] for row in db.execute("SELECT name FROM sqlite_master WHERE type = 'table'")}
    missing = TABLES.keys() - existing - OPTIONAL_TABLES
    if missing:
        raise ValueError(f"Missing SQLite tables: {', '.join(sorted(missing))}")
    tables = {table: key for table, key in TABLES.items() if table in existing}

    targets = ', '.join(f'public.{table}' for table in tables)
    print(r'\set ON_ERROR_STOP on', r'\encoding UTF8', 'BEGIN;',
          "SET LOCAL TIME ZONE 'UTC';", "SET LOCAL lock_timeout = '10s';",
          f'LOCK TABLE {targets} IN SHARE ROW EXCLUSIVE MODE;', sep='\n', file=out)

    counts = {}
    for table in tables:
        target = f'public.{table}'
        print(f"DO $$ BEGIN IF EXISTS (SELECT 1 FROM {target}) THEN "
              f"RAISE EXCEPTION 'Target table {table} already contains data'; "
              f"END IF; END $$;", file=out)

    for table, key in tables.items():
        target = f'public.{table}'
        rows = db.execute(f'SELECT * FROM {table} ORDER BY {key}')
        columns = ', '.join(identifier(col[0]) for col in rows.description)
        print(f'COPY {target} ({columns}) FROM STDIN;', file=out)
        counts[table] = 0
        for row in rows:
            print('\t'.join(map(copy_field, row)), file=out)
            counts[table] += 1
        print(r'\.', file=out)

    for table, count in counts.items():
        target = f'public.{table}'
        print(f"DO $$ BEGIN IF (SELECT count(*) FROM {target}) <> {count} THEN "
              f"RAISE EXCEPTION 'Unexpected row count in {table}'; "
              f"END IF; END $$;", file=out)
        if tables[table] != 'id':
            continue
        print(f"""DO $$
DECLARE
    sequence_name regclass := pg_get_serial_sequence('{target}', 'id');
    next_id bigint;
BEGIN
    IF sequence_name IS NULL THEN
        RAISE EXCEPTION 'Missing ID sequence for {table}';
    END IF;
    SELECT greatest(coalesce((SELECT max(id) FROM {target}), 0) + 1,
                    coalesce(pg_sequence_last_value(sequence_name) + 1, 1)) INTO next_id;
    EXECUTE format('ALTER SEQUENCE %s RESTART WITH %s', sequence_name, next_id);
END $$;""", file=out)
    print('COMMIT;', file=out)
    return counts


def export_file(source, output):
    uri = source.resolve().as_uri() + '?mode=ro'
    with closing(sqlite3.connect(uri, uri=True)) as db:
        temporary = tempfile.NamedTemporaryFile(
            dir=output.parent, mode='w', encoding='utf-8', newline='\n', delete=False,
        )
        try:
            with temporary as out:
                counts = export(db, out)
            # Publish only a complete export without replacing an existing file.
            os.link(temporary.name, output)
        finally:
            Path(temporary.name).unlink()
    return counts


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('sqlite', type=Path, help='Path to the SQLite database or backup')
    parser.add_argument('output', type=Path, help='Path for a new SQL file, outside Git')
    args = parser.parse_args()

    try:
        counts = export_file(args.sqlite, args.output)
    except (OSError, sqlite3.Error, ValueError) as err:
        parser.exit(1, f'Export failed: {err}\n')

    for table, count in counts.items():
        print(f'{table}: {count}')


if __name__ == '__main__':
    main()
