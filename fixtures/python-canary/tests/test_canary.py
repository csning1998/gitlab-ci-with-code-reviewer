from canary import greet


def test_greet_returns_canary() -> None:
    """Verify greet returns the expected canary string."""
    assert greet() == "canary"
