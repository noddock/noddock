"""stdio python 沟通示例

自定义python节点的固定协议（每行一个 JSON 对象，扁平结构）：
    Noddock → stdin
      get           {"type":"get","id":...,"value":...,"kind":...}  GetValue
      run           {"type":"run","code":"<main.py 内容>"}
    stdout → Noddock
      set           {"type":"set","id":...,"value":...}  code 调 SetValue
      error         {"type":"error","error":"...","traceback":"..."}  code 抛异常,error为""为正常

code（main.py）执行时 namespace 里可用：
    share_state  dict   跨请求持久状态（dict 对象常驻，修改内容跨 run 保留）
    SetValue func   设置输出参数：SetValue(param_id, value)，调用即生效，
                    一次 run 可多次调用，同一参数按序覆盖，最后一个值生效。
    GetValue func   读取输入参数：GetValue(param_id)，id 不存在返回 None。
"""
import sys
import json
import traceback
from threading import Thread

share_state = {}
params = {}  # get 行暂存，run 时注入，run 完成后清除

def main():
    while True:
        raw = sys.stdin.readline()
        if not raw:
            break
        raw = raw.strip()
        if not raw:
            continue
        line = json.loads(raw)
        t = line["type"]
        if t == "get":
            params[line["id"]] = line["value"]
        elif t == "run":
            Thread(target=execute, args=(line["code"],)).start()

def emit(msg):
    print(json.dumps(msg))
    sys.stdout.flush()

def SetValue(param_id, value):
    emit({"type": "set", "id": param_id, "value": value})

def GetValue(param_id):
    return params.get(param_id)  # id 不存在返回 None

def execute(code):
    try:
        ev = {"share_state": share_state,"SetValue": SetValue,"GetValue": GetValue}
        exec(code, ev)
        err, tb = "", ""
    except Exception as e:  # 只捕 RuntimeError 时，其他异常（NameError 等）会让 Go 侧永久等待
        err = str(e)
        tb = traceback.format_exc()
    # 先清除暂存 param 再发结束行：Go 收到结束行才会发下一轮的 get, 顺序保证清除不会误删下一轮暂存。
    params.clear()
    emit({"type": "error", "error": err, "traceback": tb})

if __name__ == "__main__": main()