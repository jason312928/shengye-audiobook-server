from __future__ import annotations

from fastapi.testclient import TestClient
from shengye.api import create_app
from shengye.config import Settings
from shengye.db import Database


def test_api_create_and_list_job(settings: Settings) -> None:
    app = create_app(settings)
    with TestClient(app) as client:
        response = client.post(
            "/api/jobs",
            files={"file": ("api.txt", "第一章\nAPI 测试正文。".encode(), "text/plain")},
            data={"options_json": "{}"},
        )
        assert response.status_code == 201, response.text
        job = response.json()
        listed = client.get("/api/jobs")
        assert listed.status_code == 200
        assert listed.json()[0]["id"] == job["id"]
        manifest = client.get(f"/api/jobs/{job['id']}/manifest")
        assert manifest.status_code == 200
        assert manifest.json()["job_id"] == job["id"]


def test_api_rejects_disguised_binary(settings: Settings) -> None:
    app = create_app(settings)
    with TestClient(app) as client:
        response = client.post(
            "/api/jobs",
            files={"file": ("bad.txt", b"abc\x00def", "text/plain")},
            data={"options_json": "{}"},
        )
        assert response.status_code == 422


def test_review_api_accepts_blank_as_silence_and_is_paginated(settings: Settings) -> None:
    app = create_app(settings)
    with TestClient(app) as client:
        created = client.post(
            "/api/jobs",
            files={"file": ("form.txt", "第一章\n需要人工修改。".encode(), "text/plain")},
            data={"options_json": "{}"},
        ).json()
        database = Database(settings)
        segment = database.chapter_segments(created["id"])[0]
        response = client.patch(
            f"/api/segments/{segment['id']}/regenerate", json={"text": ""}
        )
        assert response.status_code == 200
        assert database.get_segment(segment["id"])["model_text"] == ""  # type: ignore[index]
        review = client.get(f"/api/jobs/{created['id']}/segments/review?page=1&page_size=10")
        assert review.status_code == 200
        assert set(review.json()) >= {"items", "page", "pages", "review_total"}
