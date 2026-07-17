from __future__ import annotations

from fastapi.testclient import TestClient
from shengye.api import create_app
from shengye.config import Settings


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
