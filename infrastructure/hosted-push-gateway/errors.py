"""Public errors contain fixed messages only, never request values or secrets."""


class GatewayError(Exception):
    def __init__(self, status: int, code: str, *, retry_after: int | None = None):
        super().__init__(code)
        self.status = status
        self.code = code
        self.retry_after = retry_after


def require(condition: bool, code: str = "invalid_request", status: int = 400) -> None:
    if not condition:
        raise GatewayError(status, code)
