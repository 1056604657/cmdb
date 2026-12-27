"""Worker-only transport. Fixed hosts and reviewed catalog, no endpoint from API users."""

import json
import logging
import re
import time

import requests
from baidubce.auth import bce_v1_signer
from baidubce.auth.bce_credentials import BceCredentials
from volcengine.auth.SignerV4 import SignerV4
from volcengine.base.Request import Request
from volcengine.Credentials import Credentials

from .catalog import SOURCES, Incomplete, require

logging.getLogger("baidubce.auth.bce_v1_signer").disabled = True


class CloudHTTP:
    def __init__(self, provider, region, access, secret, token=""):
        require(
            re.fullmatch("[a-z0-9-]{1,40}", region) and access and secret,
            "worker_config",
        )
        self.provider, self.region = provider, region
        self.auth = (access, secret, token)
        self.session = requests.Session()
        self.session.trust_env = False
        self.next_call = 0

    def prepare(self, source, params):
        api = SOURCES[source]
        require(self.provider == api["provider"], "wrong_provider")
        access, secret, token = self.auth
        service = api["service"]
        params = params.copy()
        if self.provider == "baidu":
            prefix = {
                "BCC": "bcc",
                "VPC": "bcc",
                "BLB": "blb",
                "CCE": "cce",
                "EIP": "eip",
            }[service]
            host = f"{prefix}.{self.region}.baidubce.com"
            path = api["operation"].removeprefix("GET ")
            require(path.startswith("/v"))
            for arg in re.findall(r"{(\w+)}", path):
                value = params.pop(arg)
                require(
                    isinstance(value, str) and re.fullmatch(r"[\w-]+", value, re.ASCII),
                    "path_id",
                )
                path = path.replace("{" + arg + "}", value)
            headers = {b"host": host.encode()}
            if token:
                headers[b"x-bce-security-token"] = token.encode()
            query = {k.encode(): str(v).encode() for k, v in params.items()}
            headers[b"authorization"] = bce_v1_signer.sign(
                BceCredentials(access, secret), b"GET", path.encode(), headers, query
            )
            return requests.Request(
                "GET",
                "https://" + host + path,
                headers={k.decode(): v.decode() for k, v in headers.items()},
                params=params,
            ).prepare()

        r = Request()
        r.host = (
            "open.volcengineapi.com"
            if service == "storage_ebs"
            else f"{service}.{self.region}.volcengineapi.com"
        )
        r.path = "/"
        r.headers["Host"] = r.host
        r.query.update(Action=api["operation"], Version=api["api_version"])
        if service == "vke" or source == "vdisk":
            r.method = "POST"
            r.headers["Content-Type"] = "application/json"
            r.body = json.dumps(params, separators=(",", ":"))
        else:
            r.method = "GET"
            r.query.update({k: str(v) for k, v in params.items()})
        SignerV4.sign(r, Credentials(access, secret, service, self.region, token))
        return requests.Request(
            r.method,
            "https://" + r.host + "/",
            params=r.query,
            headers=r.headers,
            data=r.body,
        ).prepare()

    def __call__(self, source, params):
        for attempt in range(3):
            time.sleep(max(0, self.next_call - time.monotonic()))
            self.next_call = time.monotonic() + 0.25
            try:
                with self.session.send(
                    self.prepare(source, params), timeout=(4, 20), allow_redirects=False
                ) as response:
                    if response.status_code == 200:
                        return response.json()
                    if response.status_code not in (429, 500, 502, 503, 504):
                        raise Incomplete("http_" + str(response.status_code))
            except (requests.Timeout, requests.ConnectionError):
                pass
            time.sleep(2**attempt)
        raise Incomplete("upstream_unavailable")
