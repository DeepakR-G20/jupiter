FROM python:3.12-slim AS builder
WORKDIR /build
COPY services/risk-engine/pyproject.toml services/risk-engine/
COPY services/risk-engine/src/ services/risk-engine/src/
RUN pip install --no-cache-dir ./services/risk-engine/

FROM python:3.12-slim
RUN useradd -r -s /bin/false appuser
WORKDIR /app
COPY --from=builder /usr/local/lib/python3.12/site-packages/ /usr/local/lib/python3.12/site-packages/
COPY --from=builder /usr/local/bin/ /usr/local/bin/
USER appuser
EXPOSE 9005
CMD ["python", "-m", "risk_engine.main"]
