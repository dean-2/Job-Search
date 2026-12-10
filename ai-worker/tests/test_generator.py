from io import BytesIO
from uuid import uuid4

import pytest
from pypdf import PdfWriter

from app.generator.models import Claim, Selection
from app.generator.render import escape
from app.generator.service import InvalidSelection, selections
from app.validator.pdf import validate


def test_selection_requires_exact_verified_claim():
    claim = Claim(
        section="projects",
        evidence_source_type="project_evidence",
        evidence_source_id=uuid4(),
        claim_text="Built a Go API",
    )
    assert selections(
        [Selection(index=0, claim_text="Built a Go API")], [claim], 1
    ) == [claim]
    with pytest.raises(InvalidSelection):
        selections(
            [Selection(index=0, claim_text="Built a Go API at scale")], [claim], 1
        )
    with pytest.raises(InvalidSelection):
        selections([Selection(index=3, claim_text=claim.claim_text)], [claim], 1)


def test_escape_all_latex_specials_once():
    assert escape("A&B_100% {x} \\ ^ ~ # $") == (
        r"A\&B\_100\% \{x\} \textbackslash{} \textasciicircum{} "
        r"\textasciitilde{} \# \$"
    )


def test_pdf_must_have_one_readable_page():
    writer = PdfWriter()
    writer.add_blank_page(200, 200)
    writer.add_blank_page(200, 200)
    output = BytesIO()
    writer.write(output)
    report = validate(
        output.getvalue(), r"Overfull \hbox (21.0pt too wide)", "Name", []
    )
    assert report.page_count == 2
    assert report.overfull_hbox_max_pt == 21
    assert report.failure_reason == "page_count"
