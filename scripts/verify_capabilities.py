#!/usr/bin/env python3
"""从源码核对 storage-lock 生态的能力清单。

用法：
    python3 scripts/verify_capabilities.py --workspace /home/cc11001100/github/storage-lock

只读源码，不联网、不跑构建。规则：

  * 每个 go-*-storage 仓的 ``Capabilities()`` 方法体里声明了哪些能力；
  * 方法体只是 ``return x.Other.Capabilities()`` 或结构体内嵌了另一个 Storage
    且未覆写 Capabilities 时，记为"包装"，能力继承被包装仓；
  * 构造器里 ``s.caps = ...`` 且随后有 ``if timeProvider != nil { append ReliableTime }``
    的，记为"条件能力"（例如 berkeleydb / hbase 注入 TimeProvider 才有 ReliableTime）；
  * 声明了 CAS 与 ReliableTime 才算"可直接承载分布式锁"；
  * ``go-remote-storage`` 的能力来自服务端声明，客户端只转发，单列。
  * 不实现 Storage 接口的仓（抽象基类、工厂）单独归类。

输出 JSON。CURRENT_CAPABILITIES.md 里的数字必须与它一致。
"""
import argparse
import json
import os
import re

CAPS = ("AtomicBatch", "AtomicDelete", "CAS", "ReliableTime", "Watch")
ABSTRACT = {"go-storage", "go-sql-based-storage"}
FACTORY = {"go-sqldb-storage"}
REMOTE = "go-remote-storage"


def body_after_brace(src, idx):
    """从 idx（紧接 '{' 之后）匹配到配对的 '}'，返回其内容。"""
    depth, i = 1, idx
    while i < len(src) and depth > 0:
        if src[i] == "{":
            depth += 1
        elif src[i] == "}":
            depth -= 1
        i += 1
    return src[idx:i - 1]


def strip_go_comments(text):
    """去掉 Go 的行注释与块注释，避免注释里提到的能力名被当成声明。

    这对本脚本很关键：为了向读者解释"为什么不声明 CapabilityCAS"，
    实现里经常在方法体注释中直接写出该常量名，如果不过滤就会把
    "不声明"读成"声明"，恰好把诚实声明翻成虚标。
    """
    out = []
    i, n = 0, len(text)
    while i < n:
        c = text[i]
        if c == "/" and i + 1 < n and text[i + 1] == "/":
            while i < n and text[i] != "\n":
                i += 1
        elif c == "/" and i + 1 < n and text[i + 1] == "*":
            end = text.find("*/", i + 2)
            i = n if end < 0 else end + 2
            out.append(" ")
        elif c == '"':
            # 字符串字面量原样保留（能力常量不会出现在字符串里，但避免误伤）
            j = i + 1
            while j < n and text[j] != '"':
                j += 2 if text[j] == "\\" else 1
            out.append(text[i:j + 1])
            i = j + 1
        elif c == "`":
            j = text.find("`", i + 1)
            j = n if j < 0 else j + 1
            out.append(text[i:j])
            i = j
        else:
            out.append(c)
            i += 1
    return "".join(out)


def caps_in(text):
    return set(re.findall(r"Capability(%s)" % "|".join(CAPS), strip_go_comments(text)))


def go_files(repo_dir):
    for root, _, files in os.walk(repo_dir):
        # 按目录段判断，别用子串：早先写成 `"examples" in root`，既漏了单数的
        # `example/`，又会把路径里恰好含 "examples" 的无关目录一并跳过。
        # `example/` 下的 main.go 会以包外形式写 `postgresql_storage.PostgresqlStorage`，
        # 被下游的"内嵌包装"正则误判成本仓内嵌了自己（wraps 字段填成自身）。
        parts = root.split(os.sep)
        if ".git" in parts or "vendor" in parts or "example" in parts or "examples" in parts:
            continue
        for f in files:
            if f.endswith(".go") and not f.endswith("_test.go"):
                yield os.path.join(root, f)


def scan(repo_dir):
    """返回 dict(caps, delegate, embedded, conditional)。"""
    caps = set()
    delegate = None
    embedded = None
    conditional = False
    for path in go_files(repo_dir):
        src = strip_go_comments(open(path, encoding="utf-8", errors="ignore").read())

        for m in re.finditer(r"Capabilities\(\)\s*\[\][^{]*\{", src):
            body = body_after_brace(src, m.end())
            declared = caps_in(body)
            if declared:
                caps |= declared
            d = re.search(r"([A-Za-z_][\w.]*)\.Capabilities\(\)", body)
            if d and not declared:
                delegate = d.group(1)

        # 构造器里的 s.caps = [...] 与紧随其后的条件 append。
        for m in re.finditer(r"\.caps\s*=\s*\[\]storage\.StorageCapability\{", src):
            body = body_after_brace(src, m.end())
            declared = caps_in(body)
            if declared:
                caps |= declared
                # 只声明了 CAS/Watch 且随后靠 `append(caps, CapabilityReliableTime)`
                # 补上 ReliableTime 的，才是"条件能力"：没注入 TimeProvider 就没有。
                if "CapabilityReliableTime" not in declared:
                    if re.search(r"append\([^)]*CapabilityReliableTime", src):
                        conditional = True

        # 内嵌另一个 Storage 结构体（如 *s3_storage.S3Storage）。
        em = re.search(r"\*([a-z0-9_]+)_storage\.([A-Z][A-Za-z0-9]*Storage)\b", src)
        if em and embedded is None and "Capabilities()" not in src:
            embedded = "go-%s-storage" % em.group(1)

    if not caps and delegate is None and embedded:
        delegate = embedded
    if delegate and delegate.startswith("go-") is False:
        # 形如 S3Storage 的类型名，去同仓 import 里找真实包路径。
        for path in go_files(repo_dir):
            src = open(path, encoding="utf-8", errors="ignore").read()
            if delegate + ".Capabilities()" in src:
                imps = re.findall(r"\"github\.com/storage-lock/(go-[a-z0-9-]+-storage)\"", src)
                if imps:
                    delegate = imps[0]
                    break
    return {"caps": sorted(caps), "delegate": delegate,
            "embedded": embedded, "conditional": conditional}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--workspace", required=True)
    args = ap.parse_args()
    ws = args.workspace

    repos = sorted(
        d for d in os.listdir(ws)
        if d.startswith("go-") and d.endswith("-storage")
        and os.path.isfile(os.path.join(ws, d, "go.mod"))
    )
    raw = {r: scan(os.path.join(ws, r)) for r in repos}

    def resolve(name, seen=()):
        if name in seen or name not in raw:
            return set()
        info = raw[name]
        if info["caps"]:
            return set(info["caps"])
        if info["delegate"] and info["delegate"] in raw:
            return resolve(info["delegate"], seen + (name,))
        return set()

    matrix = []
    for r in repos:
        if r in ABSTRACT or r in FACTORY or r == REMOTE:
            continue
        info = raw[r]
        caps = resolve(r)
        if info["caps"]:
            kind = "conditional" if info["conditional"] else "native"
        elif info["delegate"] or info["embedded"]:
            kind = "wrapper"
        elif caps:
            kind = "wrapper"
        else:
            kind = "unknown"
        matrix.append({
            "repo": r,
            "caps": sorted(caps),
            "kind": kind,
            "wraps": info["delegate"] or info["embedded"] or "",
            "usable": "CAS" in caps and "ReliableTime" in caps,
        })

    locks_repos = sorted(
        d for d in os.listdir(ws)
        if d.startswith("go-") and d.endswith("-locks")
        and os.path.isfile(os.path.join(ws, d, "go.mod"))
    )

    out = {
        "storage_repos": len(repos),
        "abstract_repos": sorted(ABSTRACT & set(repos)),
        "factory_repos": sorted(FACTORY & set(repos)),
        "remote": REMOTE if REMOTE in repos else "",
        "concrete_backends": len(matrix),
        "by_kind": {k: sum(1 for m in matrix if m["kind"] == k)
                    for k in ("native", "conditional", "wrapper", "unknown")},
        "usable_as_lock": sum(1 for m in matrix if m["usable"]),
        "not_usable": sorted(m["repo"] for m in matrix if not m["usable"]),
        "with_atomic_delete": sorted(m["repo"] for m in matrix if "AtomicDelete" in m["caps"]),
        "with_atomic_batch": sorted(m["repo"] for m in matrix if "AtomicBatch" in m["caps"]),
        "without_watch": sorted(m["repo"] for m in matrix if "Watch" not in m["caps"]),
        "locks_repos": len(locks_repos),
        "locks_repo_names": locks_repos,
        "matrix": matrix,
    }
    print(json.dumps(out, indent=2, ensure_ascii=False))


if __name__ == "__main__":
    main()
