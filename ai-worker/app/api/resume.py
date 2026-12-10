from fastapi import APIRouter, HTTPException, Request
from pydantic import ValidationError

from app.llm.router import ModelUnavailable
from app.parser.documents import InvalidDocument
from app.parser.models import ParseRequest, ParseResponse

REQUEST_LIMIT = 7 * 1024 * 1024
router = APIRouter()


@router.post("/internal/v1/parse-resume", response_model=ParseResponse)
async def parse_resume(request: Request) -> ParseResponse:
    media_type = (
        request.headers.get("content-type", "").split(";", 1)[0].strip().lower()
    )
    if media_type != "application/json":
        raise HTTPException(415, "Expected application/json")
    raw = bytearray()
    async for chunk in request.stream():
        if len(raw) + len(chunk) > REQUEST_LIMIT:
            raise HTTPException(413, "Resume request is too large")
        raw.extend(chunk)
    try:
        payload = ParseRequest.model_validate_json(raw)
    except ValidationError:
        raise HTTPException(422, "Invalid resume request") from None
    parser = request.app.state.resume_parser
    if parser is None:
        raise HTTPException(503, "Resume extraction model is not configured")
    try:
        return await parser.parse(payload)
    except InvalidDocument as error:
        raise HTTPException(422, str(error)) from None
    except ModelUnavailable:
        raise HTTPException(502, "Resume extraction failed") from None
