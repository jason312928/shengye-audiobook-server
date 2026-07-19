from __future__ import annotations

from pathlib import Path

from audiobook.config import Settings
from audiobook.db import Database
from sqlalchemy import text


def test_default_database_follows_data_directory(tmp_path: Path) -> None:
    data_dir = tmp_path / "application-data"
    settings = Settings(
        _env_file=None,
        data_dir=data_dir,
        model_cache=tmp_path / "models",
        static_dir=tmp_path / "static",
    )

    assert settings.database_url == f"sqlite:///{data_dir / 'db' / 'audiobook.sqlite3'}"
    settings.ensure_directories()
    assert settings.database_dir.is_dir()


def test_sqlite_connections_enable_wal_foreign_keys_and_busy_timeout(
    settings: Settings,
) -> None:
    database = Database(settings)
    database.initialize()

    with database.connection() as session:
        journal_mode = session.scalar(text("PRAGMA journal_mode"))
        foreign_keys = session.scalar(text("PRAGMA foreign_keys"))
        busy_timeout = session.scalar(text("PRAGMA busy_timeout"))
        synchronous = session.scalar(text("PRAGMA synchronous"))

    assert str(journal_mode).lower() == "wal"
    assert foreign_keys == 1
    assert busy_timeout == 30_000
    assert synchronous == 1  # NORMAL
