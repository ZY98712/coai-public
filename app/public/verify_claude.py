#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
验证中转站的 Claude 是不是官方模型（思考签名测试）。

原理：Claude 每次思考，Anthropic 都会给这段思考加一个加密签名。把对话发回去时，
官方服务器会检查签名，签名被改过就一定拒绝（报错 Invalid `signature` in `thinking`
block）。冒充的模型没有 Anthropic 的密钥，验证不了签名，改过的签名它通常照样接受。

用法：
    python3 verify_claude.py <网站地址> <API Key> [模型]
例如：
    python3 verify_claude.py https://chat.zmindai.com sk-xxxxxxxx claude-sonnet-5-5

只用 Python 自带的库，不用安装任何东西。会发 3 次请求，按正常价格扣几个点。
你的 Key 只发给你填的网站地址，不会发到别处。可以拿它测任何中转站。

局限（请一定看）：这是抽查，不是证明。
  - 只能说明背后是不是 Claude，分不出是 Opus 还是 Sonnet 这样的具体型号；
  - 号池（拿订阅账号转成 API）背后也是真 Claude，照样会通过；
  - 中转站可以只把像测试的请求转给官方，或者记住自己发出去的假签名来模仿官方报错。
  所以别只测一次：隔一段时间、在正常聊天中途再测。详见
  https://chat.zmindai.com/verify.html 的“能说明什么、不能说明什么”。
"""
import copy
import json
import sys
import urllib.error
import urllib.request

QUESTIONS = [
    "一个笼子里有鸡和兔共 35 只，脚共 94 只。鸡和兔各几只？请先认真想清楚再回答。",
    "甲乙两人从相距 120 千米的两地同时出发相向而行，甲每小时走 7 千米，乙每小时走 5 千米。"
    "一只狗从甲出发，以每小时 15 千米的速度在两人之间来回跑，直到两人相遇。狗一共跑了多少千米？请先推理再回答。",
]


def post(base, key, body):
    url = base.rstrip("/") + "/v1/messages"
    req = urllib.request.Request(url, data=json.dumps(body).encode("utf-8"), method="POST")
    req.add_header("x-api-key", key)
    req.add_header("anthropic-version", "2023-06-01")
    req.add_header("content-type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=600) as resp:
            status, text = resp.status, resp.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        status, text = e.code, e.read().decode("utf-8", "replace")
    except Exception as e:  # network error
        return 0, {"type": "error", "error": {"message": str(e)}}
    try:
        data = json.loads(text.strip() or "null")
    except ValueError:
        data = {"type": "error", "error": {"message": text.strip()[:300]}}
    return status, data


def error_of(status, data):
    """The error message, or "" when the request succeeded."""
    if isinstance(data, dict) and (data.get("type") == "error" or "error" in data):
        err = data.get("error")
        if isinstance(err, dict):
            return str(err.get("message") or err) or "error"
        return str(err or data)
    if status >= 400 or status == 0:
        return "HTTP %d" % status
    return ""


def tamper(signature):
    """Change one character in the middle of the signature."""
    i = len(signature) // 2
    c = signature[i]
    return signature[:i] + ("B" if c == "A" else "A") + signature[i + 1:]


def main():
    if len(sys.argv) < 3:
        print(__doc__)
        sys.exit(2)
    base, key = sys.argv[1], sys.argv[2]
    model = sys.argv[3] if len(sys.argv) > 3 else "claude-sonnet-5-5"

    def ask(messages):
        return post(base, key, {
            "model": model,
            "max_tokens": 4000,
            "thinking": {"type": "adaptive"},
            "output_config": {"effort": "high"},
            "messages": messages,
        })

    print("第 1 步：问一道需要推理的题，拿到带签名的思考 …")
    first, question = None, None
    for q in QUESTIONS:
        status, data = ask([{"role": "user", "content": q}])
        err = error_of(status, data)
        if err:
            print("  请求失败：%s" % err)
            print("结论：无法判断（请检查网站地址、Key 和模型名）。")
            sys.exit(1)
        blocks = data.get("content") or []
        if any(b.get("type") == "thinking" and b.get("signature") for b in blocks):
            first, question = data, q
            break
        print("  这次模型没有思考，换一道题再试 …")
    if first is None:
        print("结论：无法判断（模型两次都没有思考，换一个 Claude 5 系列模型再试）。")
        sys.exit(1)
    print("  编号：%s    模型：%s（这两项都由网站返回，只作参考）" % (first.get("id"), first.get("model")))
    if not str(first.get("id", "")).startswith("msg_"):
        print("  注意：官方 Claude 的编号以 msg_ 开头，这个不是。")

    content = first["content"]
    follow = {"role": "user", "content": "请用另一种方法验算一遍，只回答最后的结果。"}

    print("第 2 步：把回答原样放回对话，再追问一句（应该正常回答）…")
    status, data = ask([{"role": "user", "content": question},
                        {"role": "assistant", "content": content}, follow])
    err = error_of(status, data)
    if err:
        print("  请求失败：%s" % err)
        print("结论：无法判断（原样发回的对话就失败了，可能是网站或线路的问题）。")
        sys.exit(1)
    print("  正常回答。")

    print("第 3 步：把签名改掉一个字符再发（官方接口应该拒绝）…")
    changed = copy.deepcopy(content)
    for b in changed:
        if b.get("type") == "thinking" and b.get("signature"):
            b["signature"] = tamper(b["signature"])
            break
    status, data = ask([{"role": "user", "content": question},
                        {"role": "assistant", "content": changed}, follow])
    err = error_of(status, data)
    if err and "signature" in err.lower():
        print("  被拒绝：%s" % err[:160])
        print("\n结论：通过。改过的签名被拒绝，报错和 Anthropic 官方接口一致，"
              "说明这次请求背后很可能是官方 Claude。")
        print("注意：这只是一次抽查。它看不出具体型号（Opus 还是 Sonnet），也可能被专门针对；"
              "建议隔一段时间再测。详见 https://chat.zmindai.com/verify.html")
        sys.exit(0)
    if err:
        print("  返回了别的错误：%s" % err[:200])
        print("\n结论：无法判断（不是签名错误，稍后再试一次）。")
        sys.exit(1)
    print("  改过的签名也被接受了，还正常回答了。")
    print("\n结论：没通过。官方接口一定会拒绝改过的签名，这里却照样回答了。")
    print("要么背后不是官方 Claude，要么网站没有把思考块原样转给官方（多轮对话的效果也会打折扣）。"
          "可以拿这个结果去问网站客服。")
    sys.exit(3)


if __name__ == "__main__":
    main()
