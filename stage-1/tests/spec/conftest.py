import uuid

import pytest

import support


@pytest.fixture(scope="session", autouse=True)
def _ready():
    support.wait_healthy()


@pytest.fixture
def svc():
    """The service after a reset to the small fleet of `support.fleet()`."""
    service = support.Service()
    support.ok(service.reset(support.fleet()), 204)
    yield service
    service.close()


@pytest.fixture
def blank():
    """The service without a reset: the check sends its own."""
    service = support.Service()
    yield service
    service.close()


@pytest.fixture(scope="session")
def starting():
    """A second container of the same image, planning with the starting policy of §14.
    Yields its address; the container is removed at the end."""
    image = support.docker("inspect", "-f", "{{.Image}}")
    name = f"spec-tester-starting-{uuid.uuid4().hex[:8]}"
    support.docker_run("run", "-d", "--name", name, "--cpus", "2", "--memory", "3g",
                       "-e", "PORT=8080", "-e", "EXPOSURE_POLICY=starting",
                       "-p", "127.0.0.1::8080", image)
    try:
        port = support.docker_run("port", name, "8080").split(":")[-1]
        url = f"http://127.0.0.1:{port}"
        support.wait_healthy(base_url=url)
        yield url
    finally:
        support.docker_run("rm", "-f", name)


def pytest_terminal_summary(terminalreporter):
    for line in support.REPORT:
        terminalreporter.write_line(line)
