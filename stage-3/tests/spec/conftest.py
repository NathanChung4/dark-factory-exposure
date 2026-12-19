import contextlib
import pathlib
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


@contextlib.contextmanager
def container(role, image, *options):
    """Run a container of `image` under the limits of §2 and give its address."""
    name = f"spec-tester-{role}-{uuid.uuid4().hex[:8]}"
    support.docker_run("run", "-d", "--name", name, "--cpus", "2", "--memory", "3g",
                       "-e", "PORT=8080", "-p", "127.0.0.1::8080", *options, image)
    try:
        url = "http://127.0.0.1:" + support.docker_run("port", name, "8080").split(":")[-1]
        support.wait_healthy(base_url=url)
        yield url
    finally:
        support.docker_run("rm", "-f", name)


@pytest.fixture(scope="session")
def starting():
    """A second container of the same image, planning with the starting policy of §14.
    Yields its address; the container is removed at the end."""
    image = support.docker("inspect", "-f", "{{.Image}}")
    with container("starting", image, "-e", "EXPOSURE_POLICY=starting") as url:
        yield url


@pytest.fixture(scope="session")
def stage_1():
    """The stage 1 service, built from the frozen folder beside this stage's. Yields its
    address; the container is removed at the end."""
    folder = pathlib.Path(__file__).resolve().parents[3] / "stage-1"
    assert (folder / "Dockerfile").is_file(), f"upgrade checks need the stage 1 folder: {folder}"
    support.docker_run("build", "-q", "-t", "spec-tester-previous", str(folder))
    with container("previous", "spec-tester-previous") as url:
        yield url


def pytest_terminal_summary(terminalreporter):
    took, what = support.SLOWEST
    terminalreporter.write_line(f"slowest request {took:.3f} s: {what}")
    for line in support.REPORT:
        terminalreporter.write_line(line)
