"""Public errors contain fixed messages only, never request values or secrets."""


class GatewayError(Exception):
    def __init__(self, status: int, code: str):
        super().__init__(code)
        self.status = status
        self.code = code


def require(condition: bool, code: str = "invalid_request", status: int = 400) -> None:
    if not condition:
        raise GatewayError(status, code)
