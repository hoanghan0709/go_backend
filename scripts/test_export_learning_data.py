import sqlite3
import tempfile
import unittest
from contextlib import closing
from pathlib import Path

from export_learning_data import OPTIONAL_TABLES, TABLES, export_file


class ExportLearningDataTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.source = Path(directory.name) / 'source.db'
        self.output = Path(directory.name) / 'learning.sql'

    def create_source(self, skip=()):
        with closing(sqlite3.connect(self.source)) as db, db:
            for table, key in TABLES.items():
                if table not in skip:
                    db.execute(f'CREATE TABLE {table} ({key} INTEGER PRIMARY KEY, content TEXT)')
            db.execute('CREATE TABLE users (email TEXT, password TEXT)')
            db.execute('INSERT INTO users VALUES (?, ?)', ('sample@local.invalid', 'private-value'))
            db.execute('INSERT INTO questions VALUES (?, ?)', (7, 'Tiếng Việt\t\\.\nDòng hai'))
            if 'common_mistakes' not in skip:
                db.execute('INSERT INTO common_mistakes VALUES (?, ?)', (7, None))

    def test_content_export_preserves_keys_and_escapes_copy_fields(self):
        self.create_source()

        counts = export_file(self.source, self.output)
        sql = self.output.read_text(encoding='utf-8')

        self.assertEqual(counts['questions'], 1)
        self.assertEqual(counts['common_mistakes'], 1)
        self.assertIn('7\t' + r'Tiếng Việt\t\\.\nDòng hai' + '\n', sql)
        self.assertIn('7\t\\N\n', sql)
        self.assertNotIn("pg_get_serial_sequence('public.common_mistakes'", sql)
        self.assertNotIn('private-value', sql)
        self.assertNotIn('public.users', sql)
        self.assertTrue(sql.endswith('COMMIT;\n'))

    def test_legacy_source_without_new_tables(self):
        self.create_source(skip=OPTIONAL_TABLES)
        self.assertTrue(OPTIONAL_TABLES.isdisjoint(export_file(self.source, self.output)))

    def test_existing_output_is_preserved(self):
        self.create_source()
        self.output.write_text('previous export', encoding='utf-8')
        with self.assertRaises(FileExistsError):
            export_file(self.source, self.output)
        self.assertEqual(self.output.read_text(encoding='utf-8'), 'previous export')

    def test_invalid_database_leaves_no_partial_file(self):
        self.create_source(skip={'answers'})
        with self.assertRaisesRegex(ValueError, 'Missing SQLite tables: answers'):
            export_file(self.source, self.output)
        self.assertFalse(self.output.exists())
        self.assertEqual(list(self.output.parent.iterdir()), [self.source])


if __name__ == '__main__':
    unittest.main()
