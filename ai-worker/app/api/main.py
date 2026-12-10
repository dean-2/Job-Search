from secrets import compare_digest

from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse

from app.core.config import Settings


def create_app(settings: Settings | None = None) -> FastAPI:
    settings = settings if settings is not None else Settings()
    expected = settings.internal_token.get_secret_value().encode("ascii")
    app = FastAPI(docs_url=None, redoc_url=None, openapi_url=None)

    @app.middleware("http")
    async def require_internal_token(request: Request, call_next):
        if request.method == "GET" and request.url.path == "/health":
            return await call_next(request)
        headers = request.headers.getlist("authorization")
        if len(headers) == 1:
            scheme, _, token = headers[0].partition(" ")
            if scheme.lower() == "bearer" and compare_digest(
                token.encode("latin-1"), expected
            ):
                return await call_next(request)
        return JSONResponse(
            {"detail": "Authentication required"},
            status_code=401,
            headers={"WWW-Authenticate": "Bearer"},
        )

    @app.get("/health")
    def health() -> dict[str, str]:
        return {"status": "ok"}

    return app
