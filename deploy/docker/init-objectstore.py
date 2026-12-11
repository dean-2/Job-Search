import subprocess

subprocess.run(
    ["awslocal", "s3api", "create-bucket", "--bucket", "jobpilot-documents"],
    check=True,
)
