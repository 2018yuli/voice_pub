from dataclasses import dataclass


@dataclass
class ComponentState:
    enabled: bool = True
    ready: bool = False
    error: str = ""

    def as_dict(self) -> dict:
        if not self.enabled:
            status = "disabled"
        elif self.ready:
            status = "ready"
        elif self.error:
            status = "error"
        else:
            status = "initializing"
        payload = {"status": status, "ready": self.ready, "enabled": self.enabled}
        if self.error:
            payload["error"] = self.error
        return payload
