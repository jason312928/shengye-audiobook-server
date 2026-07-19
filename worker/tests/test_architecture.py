import ast
import tomllib
from pathlib import Path

PACKAGE = Path(__file__).parents[1] / "src" / "audiobook"
PROJECT = PACKAGE.parents[2]


def imported_modules(module: str) -> set[str]:
    tree = ast.parse((PACKAGE / f"{module}.py").read_text(encoding="utf-8"))
    imports: set[str] = set()
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            imports.update(alias.name for alias in node.names)
        elif isinstance(node, ast.ImportFrom) and node.module:
            imports.add(node.module)
    return imports


def test_worker_does_not_depend_on_http_adapter() -> None:
    imports = imported_modules("worker")
    assert not any(name == "fastapi" or name.startswith("fastapi.") for name in imports)
    assert not any(name == "uvicorn" or name.startswith("uvicorn.") for name in imports)


def test_http_framework_is_not_a_worker_dependency() -> None:
    project = tomllib.loads((PROJECT / "pyproject.toml").read_text(encoding="utf-8"))
    core = project["project"]["dependencies"]
    assert not any(
        dependency.startswith(("fastapi", "uvicorn", "python-multipart")) for dependency in core
    )


def test_python_worker_contains_no_http_entrypoint() -> None:
    assert not (PACKAGE / "api.py").exists()
    assert not (PACKAGE / "api_main.py").exists()
