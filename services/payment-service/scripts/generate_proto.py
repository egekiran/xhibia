"""Compile shared proto/payment.proto into package-local Python gRPC stubs."""

from __future__ import annotations

import re
import sys
from pathlib import Path

from grpc_tools import protoc


def main() -> None:
    service_dir = Path(__file__).resolve().parent.parent
    default_proto_dir = service_dir.parent.parent / "proto"
    proto_dir = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else default_proto_dir
    out_dir = service_dir / "app" / "grpc" / "generated"
    out_dir.mkdir(parents=True, exist_ok=True)
    (out_dir / "__init__.py").touch(exist_ok=True)

    proto_file = proto_dir / "payment.proto"
    if not proto_file.is_file():
        raise FileNotFoundError(f"Proto file not found: {proto_file}")

    args = [
        "grpc_tools.protoc",
        f"-I{proto_dir}",
        f"--python_out={out_dir}",
        f"--pyi_out={out_dir}",
        f"--grpc_python_out={out_dir}",
        str(proto_file),
    ]

    exit_code = protoc.main(args)
    if exit_code != 0:
        raise SystemExit(exit_code)

    # Rewrite top-level protobuf import inside generated gRPC stub to a relative package import.
    grpc_stub = out_dir / "payment_pb2_grpc.py"
    content = grpc_stub.read_text(encoding="utf-8")
    updated = re.sub(
        r"^import payment_pb2 as payment__pb2$",
        "from . import payment_pb2 as payment__pb2",
        content,
        flags=re.MULTILINE,
    )
    grpc_stub.write_text(updated, encoding="utf-8")
    print(f"Generated gRPC stubs in {out_dir}")


if __name__ == "__main__":
    main()
