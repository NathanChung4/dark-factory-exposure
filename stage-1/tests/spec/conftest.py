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
