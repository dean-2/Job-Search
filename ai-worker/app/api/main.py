from collections.abc import AsyncIterator
from contextlib import asynccontextmanager
from secrets import compare_digest

import httpx
from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse

from app.api.resume import router as resume_router
from app.core.config import Settings
from app.llm.router import ChatCompletionsProvider, Router
from app.parser.service import ResumeParser
from app.streams.worker import analysis_worker


def create_app(
    settings: Settings | None = None, parser: ResumeParser | None = None
) -> FastAPI:
    settings = settings if settings is not None else Settings()
    expected = settings.internal_token.get_secret_value().encode("ascii")

    @asynccontextmanager
    async def lifespan(app: FastAPI) -> AsyncIterator[None]:
        app.state.resume_parser = parser
        if parser is not None or settings.llm_endpoint is None:
            yield
            return
        async with httpx.AsyncClient(
            timeout=settings.llm_timeout_seconds,
            follow_redirects=False,
        ) as client:
            provider = ChatCompletionsProvider(
                client, str(settings.llm_endpoint), settings.llm_api_key
            )
            models = Router(
                provider,
                settings.llm_extraction_model,
                settings.llm_generation_model,
            )
            app.state.resume_parser = ResumeParser(models)
            async with analysis_worker(settings.redis_url, models):
                yield

    app = FastAPI(docs_url=None, redoc_url=None, openapi_url=None, lifespan=lifespan)
    app.include_router(resume_router)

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
