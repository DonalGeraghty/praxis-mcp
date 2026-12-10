FROM python:3.12-slim
WORKDIR /app
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt && useradd --create-home praxis
COPY server.py janus_client.py oauth_gate.py ./
USER praxis
ENV PORT=8080 PYTHONUNBUFFERED=1
CMD ["python", "server.py"]
