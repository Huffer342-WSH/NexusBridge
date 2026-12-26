"""仅为项目内的临时测试启动两个本机 qB 实例。"""
import base64
from contextlib import contextmanager, ExitStack
import hashlib
import http.cookiejar
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
HOST = "127.0.0.1"


def pick_port():
    with socket.socket() as sock:
        sock.bind((HOST, 0))
        return sock.getsockname()[1]


def executable(path):
    if path:
        binary = path.resolve()
    else:
        cached = ROOT / "dist/test-tools/qb-5.3.2/qbittorrent.exe"
        if os.name == "nt" and cached.is_file():
            binary = cached
        else:
            name = "qbittorrent.exe" if os.name == "nt" else "qbittorrent-nox"
            binary = Path(shutil.which(name) or name).resolve()
    if not binary.is_file():
        raise RuntimeError("找不到本地 qBittorrent，请用 --qb 指定程序路径")
    return binary


def write_profile(directory, web_port, peer_port, password):
    config = directory / "qBittorrent/config"
    config.mkdir(parents=True)
    save = directory / "downloads"
    save.mkdir()
    salt = os.urandom(16)
    digest = hashlib.pbkdf2_hmac("sha512", password.encode(), salt, 100000)
    secret = ":".join(base64.b64encode(item).decode() for item in (salt, digest))
    extension = ".ini" if os.name == "nt" else ".conf"
    # 两套 WebUI 键分别对应新旧 qB 配置布局。
    web = {
        "Enabled": "true", "Address": HOST, "Port": str(web_port),
        "LocalHostAuth": "true", "UseUPnP": "false", "Username": "admin",
        "Password_PBKDF2": f'"@ByteArray({secret})"',
    }
    settings = {
        "Application": {
            r"FileLogger\Enabled": "false",
            r"GUI\Notifications\TorrentAdded": "false",
        },
        # 隐藏窗口不会关闭托盘通知，必须在两个临时实例启动前分别禁用。
        "GUI": {
            "StartUpWindowState": "Hidden",
            r"Notifications\Enabled": "false",
        },
        "Network": {"PortForwardingEnabled": "false"},
        "BitTorrent": {
            r"Session\DefaultSavePath": save.as_posix(),
            r"Session\InterfaceAddress": HOST,
            r"Session\Port": str(peer_port),
            r"Session\DHTEnabled": "false",
            r"Session\LSDEnabled": "false",
            r"Session\PeXEnabled": "false",
            r"Session\Preallocation": "false",
            r"Session\QueueingSystemEnabled": "false",
        },
        "Preferences": {
            r"Advanced\updateCheck": "false",
            r"General\NoSplashScreen": "true",
            r"MailNotification\enabled": "false",
            r"Connection\UPnP": "false",
            r"Connection\ResolvePeerCountries": "false",
            **{"WebUI\\" + k: v for k, v in web.items()},
        },
        "WebUI": web,
    }
    with (config / ("qBittorrent" + extension)).open("w", encoding="utf-8") as out:
        for section, values in settings.items():
            print(f"[{section}]", file=out)
            for key, value in values.items():
                print(f"{key}={value}", file=out)
            print(file=out)
    return save


@contextmanager
def instance(binary, work, env, role):
    directory = work / role
    web_port, peer_port = pick_port(), pick_port()
    while peer_port == web_port:
        peer_port = pick_port()
    password = secrets.token_hex(24)
    save = write_profile(directory, web_port, peer_port, password)
    base = f"http://{HOST}:{web_port}"
    cookies = http.cookiejar.CookieJar()
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                         urllib.request.HTTPCookieProcessor(cookies))

    def api(method, **fields):
        data = urllib.parse.urlencode(fields).encode() if fields else None
        req = urllib.request.Request(base + "/api/v2/" + method, data, {"Referer": base + "/", "Origin": base})
        with opener.open(req, timeout=3) as response:
            return response.read()

    cmd = [str(binary), f"--profile={directory}", "--confirm-legal-notice",
           f"--webui-port={web_port}", f"--torrenting-port={peer_port}"]
    startup = None
    if os.name == "nt":
        cmd.append("--no-splash")
        startup = subprocess.STARTUPINFO()
        startup.dwFlags |= subprocess.STARTF_USESHOWWINDOW
        startup.wShowWindow = subprocess.SW_HIDE
    child_env = dict(env, HOME=str(directory), XDG_CONFIG_HOME=str(directory / "config"),
                     XDG_CACHE_HOME=str(directory / "cache"), XDG_DATA_HOME=str(directory / "data"))
    process = subprocess.Popen(cmd, env=child_env, cwd=directory, stdin=subprocess.DEVNULL,
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, startupinfo=startup)
    owned = False
    try:
        deadline = time.monotonic() + 25
        while True:
            if process.poll() is not None:
                raise RuntimeError(f"{role} qB 提前退出，退出码 {process.returncode}")
            try:
                api("auth/login", username="admin", password=password)
            except urllib.error.URLError as exc:
                if time.monotonic() > deadline:
                    raise RuntimeError(f"{role} qB WebUI 未就绪：{exc}") from exc
                time.sleep(0.2)
                continue
            if not any(c.name in ("SID", f"QBT_SID_{web_port}") and c.value for c in cookies):
                raise RuntimeError(f"{role} qB 临时身份认证失败")
            break
        settings = json.loads(api("app/preferences"))
        if Path(settings["save_path"]).resolve() != save.resolve() or json.loads(api("torrents/info")):
            raise RuntimeError("实例不是本次空白测试目录，拒绝执行")
        owned = True
        expected = dict(web_ui_address=HOST, current_interface_address=HOST, listen_port=peer_port,
                        upnp=False, dht=False, lsd=False, pex=False)
        if "mail_notification_enabled" in settings:
            expected["mail_notification_enabled"] = False
        invalid = [key for key, val in expected.items() if settings.get(key) != val]
        if invalid:
            raise RuntimeError(f"qB 未按预期加载本地设置：{invalid}")
        print(f"{role} qB {api('app/version').decode()} 已就绪，回环端口 {web_port}/{peer_port}", flush=True)
        yield {f"NB_TEST_{role}_{key}": value for key, value in
               dict(PORT=str(web_port), PEER=str(peer_port), PASSWORD=password, SAVE=str(save)).items()}
    finally:
        if process.poll() is None:
            if owned:
                try:
                    api("app/shutdown", local="1")
                    process.wait(timeout=10)
                except (OSError, subprocess.TimeoutExpired):
                    pass
            if process.poll() is None:
                process.kill()
                process.wait(timeout=10)


@contextmanager
def local_pair(work, env, qb_exe):
    binary = executable(qb_exe)
    if not work.resolve().is_relative_to((ROOT / "tests/output").resolve()):
        raise RuntimeError("临时目录必须位于工程内")
    result = env.copy()
    with ExitStack() as stack:
        for role in ("SEED", "CLIENT"):
            result.update(stack.enter_context(instance(binary, work, env, role)))
        yield result
