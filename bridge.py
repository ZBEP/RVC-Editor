"""Stdio adapter to the PyTorch runtime shipped with RVC. One request at a time."""
import json
import os
import sys
import traceback

# Reserve stdout for the protocol even when native libraries print diagnostics.
reply = os.fdopen(os.dup(1), "wb", buffering=0)
os.dup2(2, 1)
root = os.getcwd()
sys.path.insert(0, root)
from dotenv import load_dotenv

load_dotenv(os.path.join(root, ".env"))
for key, path in (("weight_root", "assets/weights"), ("index_root", "logs"),
                  ("outside_index_root", "logs"), ("rmvpe_root", "assets/rmvpe")):
    os.environ.setdefault(key, path)

from configs.config import Config
import infer.modules.vc

# Use the bundled hop-length implementation privately, without patching WebUI.
infer.modules.vc.__path__.insert(0, os.path.join(
    os.path.dirname(__file__), "mangio-crepe", "on", "infer", "modules", "vc"))
from infer.modules.vc import pipeline, modules

vc = modules.VC(Config())
loaded = None
for line in sys.stdin.buffer:
    try:
        p = json.loads(line)
        model = p["model"]
        key = (model, os.stat(os.path.join(os.environ["weight_root"], model)).st_mtime_ns)
        if loaded != key:
            loaded = None
            vc.get_vc(model, 0.33, 0.33)
            vc.cpt = None  # The network already owns the weights.
            loaded = key
        info, audio = vc.vc_single(
            0, p["input"], p["pitch"], None, p["f0_method"], p["index"], "",
            p["index_rate"], p["filter_radius"], p["resample_sr"],
            p["rms_mix_rate"], p["protect"], p["crepe_hop_length"],
            editor_frames=p["segment_frames_16k"])
        if not audio or audio[0] is None:
            raise RuntimeError(info)
        modules.sf.write(p["output"], audio[1], audio[0])
        del audio
        response = {"info": info, "device": str(vc.config.device)}
    except Exception:
        response = {"error": traceback.format_exc()}
    finally:
        pipeline.input_audio_path2wav.clear()
        pipeline.cache_harvest_f0.cache_clear()
    reply.write((json.dumps(response) + "\n").encode("ascii"))

