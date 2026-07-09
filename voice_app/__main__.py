from .config import load_config, prepare_runtime_libraries
from .factory import create_app


def main() -> None:
    cfg = load_config()
    prepare_runtime_libraries(cfg)
    app = create_app(cfg)
    app.run(host=cfg.host, port=cfg.port, threaded=True)


if __name__ == "__main__":
    main()
