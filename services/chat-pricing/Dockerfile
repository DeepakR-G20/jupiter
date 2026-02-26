FROM python:3.12-slim AS builder
WORKDIR /build
COPY services/chat-pricing/pyproject.toml services/chat-pricing/
COPY services/chat-pricing/src/ services/chat-pricing/src/
RUN pip install --no-cache-dir ./services/chat-pricing/

FROM python:3.12-slim
RUN useradd -r -s /bin/false appuser
WORKDIR /app
COPY --from=builder /usr/local/lib/python3.12/site-packages/ /usr/local/lib/python3.12/site-packages/
COPY --from=builder /usr/local/bin/ /usr/local/bin/
USER appuser
EXPOSE 9006
CMD ["python", "-m", "chat_pricing.main"]
