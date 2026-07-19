from __future__ import annotations

from pathlib import Path

import pytest
from audiobook.config import Settings
from audiobook.db import Database


@pytest.fixture
def settings(tmp_path: Path) -> Settings:
    data = tmp_path / "data"
    result = Settings(
        _env_file=None,
        data_dir=data,
        database_url=f"sqlite:///{data / 'test.sqlite3'}",
        model_cache=data / "models",
    )
    result.ensure_directories()
    return result


@pytest.fixture
def database(settings: Settings) -> Database:
    result = Database(settings)
    result.initialize()
    return result
