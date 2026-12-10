import re
import unicodedata
from io import BytesIO

from pypdf import PdfReader
from pypdf.errors import PdfReadError

from app.generator.models import ValidationReport
from app.generator.render import valid_link

OVERFULL = re.compile(r"Overfull \\hbox \(([\d.]+)pt too wide\)")


def normalize(value: str) -> str:
    return "".join(unicodedata.normalize("NFKC", value).split()).casefold()


def validate(
    pdf: bytes, log: str, name: str, expected_links: list[str]
) -> ValidationReport:
    points = [float(match) for match in OVERFULL.findall(log)]
    report = ValidationReport(overfull_hbox_max_pt=max(points, default=0))
    try:
        reader = PdfReader(BytesIO(pdf))
        report.page_count = len(reader.pages)
        if report.page_count != 1:
            report.failure_reason = "page_count"
            return report
        page = reader.pages[0]
        text = normalize(page.extract_text())
        report.text_readable = len(text) >= 12 and normalize(name) in text
        urls = []
        for entry in page.get("/Annots", []):
            link = entry.get_object()
            action = link.get("/A")
            if link.get("/Subtype") != "/Link" or action is None:
                continue
            action = action.get_object()
            uri = action.get("/URI")
            if (
                action.get("/S") != "/URI"
                or not isinstance(uri, str)
                or not valid_link(uri)
            ):
                report.failure_reason = "invalid_pdf_link"
                return report
            urls.append(uri)
        report.links_valid = sorted(expected_links) == sorted(urls)
    except (PdfReadError, ValueError, TypeError, KeyError):
        report.failure_reason = "unreadable_pdf"
        return report
    if report.overfull_hbox_max_pt > 10:
        report.failure_reason = "overfull_hbox"
    elif not report.text_readable:
        report.failure_reason = "unreadable_pdf"
    elif not report.links_valid:
        report.failure_reason = "invalid_pdf_link"
    return report
