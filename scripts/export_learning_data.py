#!/usr/bin/env python3
"""Export SQLite learning content as a transactional psql input file."""

import argparse
import sqlite3
from contextlib import closing
from pathlib import Path


# Keep parents before their dependants. Never export accounts or attempt history.
TABLES = (
    'categories', 'road_signs', 'questions', 'answers', 'tests',
    'test_questions', 'exam_templates', 'crawl_records',
)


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

    targets = ', '.join(f'public.{table}' for table in TABLES)
    print(r'\set ON_ERROR_STOP on', 'BEGIN;', "SET LOCAL TIME ZONE 'UTC';",
          f'LOCK TABLE {targets} IN SHARE ROW EXCLUSIVE MODE;', sep='\n', file=out)

    counts = {}
    for table in TABLES:
        target = f'public.{table}'
        print(f"DO $$ BEGIN IF EXISTS (SELECT 1 FROM {target}) THEN "
              f"RAISE EXCEPTION 'Target table {table} already contains data'; "
              f"END IF; END $$;", file=out)

        rows = db.execute(f'SELECT * FROM {table} ORDER BY id')
        columns = ', '.join(identifier(col[0]) for col in rows.description)
        print(f'COPY {target} ({columns}) FROM STDIN;', file=out)
        counts[table] = 0
        for row in rows:
            print('\t'.join(map(copy_field, row)), file=out)
            counts[table] += 1
        print(r'\.', file=out)

    for table, count in counts.items():
        target = f'public.{table}'
        print(f"""DO $$
DECLARE
    sequence_name regclass := pg_get_serial_sequence('{target}', 'id');
    next_id bigint;
BEGIN
    IF (SELECT count(*) FROM {target}) <> {count} THEN
        RAISE EXCEPTION 'Unexpected row count in {table}';
    END IF;
    IF sequence_name IS NULL THEN
        RAISE EXCEPTION 'Missing ID sequence for {table}';
    END IF;
    SELECT greatest(coalesce((SELECT max(id) FROM {target}), 0) + 1,
                    coalesce(pg_sequence_last_value(sequence_name) + 1, 1)) INTO next_id;
    EXECUTE format('ALTER SEQUENCE %s RESTART WITH %s', sequence_name, next_id);
END $$;""", file=out)
    print('COMMIT;', file=out)
    return counts


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('sqlite', type=Path, help='Path to the SQLite database or backup')
    parser.add_argument('output', type=Path, help='Path for a new SQL file, outside Git')
    args = parser.parse_args()

    uri = args.sqlite.resolve().as_uri() + '?mode=ro'
    with closing(sqlite3.connect(uri, uri=True)) as db:
        with args.output.open('x', encoding='utf-8', newline='\n') as out:
            counts = export(db, out)

    for table, count in counts.items():
        print(f'{table}: {count}')


if __name__ == '__main__':
    main()
