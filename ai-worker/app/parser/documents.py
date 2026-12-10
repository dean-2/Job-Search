from io import BytesIO
from xml.etree.ElementTree import ParseError
from zipfile import BadZipFile, ZipFile

from defusedxml.common import DefusedXmlException
from defusedxml.ElementTree import fromstring
from pypdf import PdfReader
from pypdf.errors import PdfReadError

DOCUMENT_LIMIT = 5 * 1024 * 1024
TEXT_LIMIT = 65_536
PDF = "application/pdf"
DOCX = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
WORD = "{http://schemas.openxmlformats.org/wordprocessingml/2006/main}"


class InvalidDocument(Exception):
    """The uploaded file is invalid, unreadable, or unsupported."""


def extract_text(content: bytes, media_type: str) -> str:
    if not content or len(content) > DOCUMENT_LIMIT:
        raise InvalidDocument("Document exceeds the allowed size")
    try:
        if media_type == PDF and content.startswith(b"%PDF-"):
            text = _pdf(content)
        elif media_type == DOCX and content.startswith(b"PK\x03\x04"):
            text = _docx(content)
        else:
            raise InvalidDocument("Document format does not match its media type")
    except (
        BadZipFile,
        PdfReadError,
        ParseError,
        DefusedXmlException,
        KeyError,
        ValueError,
        OSError,
        RecursionError,
        NotImplementedError,
        RuntimeError,
    ) as error:
        raise InvalidDocument("Could not read the document") from error
    text = text.replace("\x00", "").strip()
    if not text or len(text) > TEXT_LIMIT:
        raise InvalidDocument(
            "Document must contain readable text within the supported length"
        )
    return text


def _pdf(content: bytes) -> str:
    reader = PdfReader(BytesIO(content))
    if reader.is_encrypted or len(reader.pages) > 25:
        raise InvalidDocument("PDF must be unencrypted and contain at most 25 pages")
    parts = []
    size = 0
    for page in reader.pages:
        text = page.extract_text()
        size += len(text) + 1
        if size > TEXT_LIMIT:
            raise InvalidDocument("PDF text exceeded its length limit")
        parts.append(text)
    return "\n".join(parts)


def _docx(content: bytes) -> str:
    with ZipFile(BytesIO(content)) as archive:
        entries = archive.infolist()
        if (
            len(entries) > 256
            or sum(item.file_size for item in entries) > 20 * 1024 * 1024
        ):
            raise InvalidDocument("DOCX archive exceeded its expansion limit")
        if len(archive.namelist()) != len(set(archive.namelist())):
            raise InvalidDocument("DOCX contains duplicate entries")
        if "[Content_Types].xml" not in archive.namelist():
            raise InvalidDocument("DOCX has no content type manifest")
        with archive.open("word/document.xml") as xml:
            main_document = xml.read(2 * 1024 * 1024 + 1)
        if len(main_document) > 2 * 1024 * 1024:
            raise InvalidDocument("DOCX main document exceeded its expansion limit")
    root = fromstring(main_document)
    if root.tag != f"{WORD}document":
        raise InvalidDocument("Invalid Word document root")
    paragraphs = []
    for paragraph in root.iter(f"{WORD}p"):
        parts = []
        for item in paragraph.iter():
            if item.tag == f"{WORD}t":
                parts.append(item.text or "")
            elif item.tag in (f"{WORD}tab", f"{WORD}br"):
                parts.append(" ")
        paragraphs.append("".join(parts))
    return "\n".join(paragraphs)
