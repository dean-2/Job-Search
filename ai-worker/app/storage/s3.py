from io import BytesIO
from urllib.parse import urlsplit

import urllib3
from minio import Minio
from minio.error import S3Error

from app.core.config import Settings
from app.storage.documents import document_key

MAX_BYTES = 16 * 1024 * 1024


class S3Storage:
    def __init__(self, settings: Settings):
        endpoint = urlsplit(settings.s3_endpoint)
        self.bucket = settings.s3_bucket
        self.client = Minio(
            endpoint.netloc,
            access_key=settings.s3_access_key.get_secret_value(),
            secret_key=settings.s3_secret_key.get_secret_value(),
            session_token=settings.s3_session_token.get_secret_value() or None,
            secure=endpoint.scheme == "https",
            region=settings.s3_region,
            http_client=urllib3.PoolManager(
                timeout=urllib3.Timeout(connect=3, read=10),
                retries=False,
            ),
        )

    def put(self, key: str, content: bytes) -> None:
        if not document_key(key) or len(content) > MAX_BYTES:
            raise ValueError("invalid S3 document key or size")
        content_type = (
            "application/pdf" if key.endswith(".pdf") else "application/x-tex"
        )
        try:
            self.client.put_object(
                self.bucket,
                key,
                BytesIO(content),
                len(content),
                content_type=content_type,
                part_size=MAX_BYTES,
                num_parallel_uploads=1,
            )
        except (S3Error, urllib3.exceptions.HTTPError) as error:
            raise OSError("S3 document write failed") from error

    def delete(self, key: str) -> None:
        if not document_key(key):
            raise ValueError("invalid S3 document key")
        try:
            self.client.remove_object(self.bucket, key)
        except (S3Error, urllib3.exceptions.HTTPError) as error:
            raise OSError("S3 document cleanup failed") from error
