from dataclasses import dataclass


@dataclass
class APIError(Exception):
    status_code: int
    message: str

    def __str__(self) -> str:
        return self.message
