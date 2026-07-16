import uvicorn

from shengye.config import get_settings


def main() -> None:
    settings = get_settings()
    uvicorn.run("shengye.api:app", host=settings.host, port=settings.port, proxy_headers=True)


if __name__ == "__main__":
    main()
