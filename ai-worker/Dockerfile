FROM python:3.11-slim
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
WORKDIR /app
RUN sed -i 's|http://deb.debian.org|https://deb.debian.org|g' /etc/apt/sources.list.d/debian.sources \
    && apt-get update \
    && apt-get install --no-install-recommends -y texlive-latex-recommended lmodern util-linux \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -g 10001 jobpilot && useradd -u 10001 -g 10001 -M jobpilot \
    && install -d -o 10001 -g 10001 -m 0700 /documents
COPY pyproject.toml ./
COPY app ./app
COPY templates ./templates
RUN python -m pip install --no-cache-dir --upgrade "pip>=26.2" "setuptools>=84.2.1" \
    && python -m pip install --no-cache-dir .
USER 10001:10001
EXPOSE 8000
CMD ["uvicorn", "app.api.main:create_app", "--factory", "--host", "0.0.0.0", "--port", "8000", "--no-access-log", "--log-config", "/app/app/core/logging.json"]
