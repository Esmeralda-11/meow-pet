#!/usr/bin/env python3
# -*- coding: utf-8 -*-
# SPDX-License-Identifier: MIT
# Copyright (c) 2026 MeowPet Contributors
# Permission is hereby granted, free of charge, to any person obtaining a copy
# of this software and associated documentation files (the "Software"), to deal
# in the Software without restriction, including without limitation the rights
# to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
# copies of the Software, and to permit persons to whom the Software is
# furnished to do so, subject to the following conditions:
# The above copyright notice and this permission notice shall be included in
# all copies or substantial portions of the Software.

"""
MeowPet Cartoon Workshop & Single-Row Redraw Unified Pipeline.

CLI Contract:
    python3 cartoon_pipeline.py --action <action> --config <json_path>

Supported Actions:
    - prepare-bundle
    - generate-cartoon
    - import-result
    - prepare-row-bundle
    - generate-row
    - apply-row

All diagnostic logs go strictly to stderr; stdout emits a single-line JSON result on exit.
"""

from __future__ import annotations

import argparse
import base64
import concurrent.futures
import importlib.util
import io
import ipaddress
import json
import math
import os
import random
import re
import shutil
import socket
import ssl
import subprocess
import sys
import tempfile
import time
import traceback
import urllib.error
import urllib.parse
import urllib.request
import uuid
from pathlib import Path
from typing import Any, Callable, Dict, List, Optional, Sequence, Tuple


def _ensure_scientific_runtime() -> None:
    """Re-exec into a local Python interpreter with Pillow + numpy + scipy if invoked via bare system python3."""
    try:
        import numpy  # noqa: F401
        import PIL.Image  # noqa: F401
        import scipy.ndimage  # noqa: F401
        return
    except ImportError:
        if os.environ.get("_MEOWPET_PY_REEXEC") == "1":
            raise
        candidates = [
            os.environ.get("MEOWPET_PYTHON", ""),
            "/opt/anaconda3/bin/python3",
            "/opt/homebrew/bin/python3",
            "/usr/local/bin/python3",
        ]
        cur_exe = os.path.realpath(sys.executable or "")
        for cand in candidates:
            if not cand or not os.path.isfile(cand) or not os.access(cand, os.X_OK):
                continue
            if os.path.realpath(cand) == cur_exe:
                continue
            try:
                chk = subprocess.run(
                    [cand, "-c", "import PIL.Image, numpy, scipy.ndimage; print('ok')"],
                    capture_output=True,
                    text=True,
                    timeout=5,
                )
                if chk.returncode == 0 and chk.stdout.strip() == "ok":
                    env = dict(os.environ)
                    env["_MEOWPET_PY_REEXEC"] = "1"
                    os.execve(cand, [cand] + sys.argv, env)
            except Exception:
                continue
        raise


_ensure_scientific_runtime()

import numpy as np  # noqa: E402
from PIL import Image, ImageDraw, ImageFont, ImageOps  # noqa: E402
from scipy import ndimage as ndi  # noqa: E402

# ---------------------------------------------------------------------------
# Constants & Canonical Sprite Specifications
# ---------------------------------------------------------------------------

CELL_W = 192
CELL_H = 208
ATLAS_COLS = 8
ATLAS_ROWS = 11
ATLAS_W = CELL_W * ATLAS_COLS   # 1536
ATLAS_H = CELL_H * ATLAS_ROWS   # 2288

DEFAULT_TEMPLATE_ID = "dahei"
DEFAULT_TEMPLATE_NAME = "大黑"

SKILL_CAPABLE_CLIENTS = {"workbuddy", "qoder", "codex", "antigravity"}

CLIENT_DISPLAY_NAMES: Dict[str, str] = {
    "antigravity": "Antigravity",
    "workbuddy": "WorkBuddy",
    "qoder": "Qoder",
    "codex": "Codex",
    "doubao": "豆包",
    "web": "画图工具",
    "api": "模型接口",
}

ANCHOR_LABELS: Dict[str, str] = {
    "front": "正面",
    "side": "侧面",
    "sleep": "趴睡",
    "hold": "拎起",
}

ROLE_TEXT_MAP: Dict[str, str] = {
    "front": "FRONT 正面",
    "left_side": "LEFT_SIDE 左侧面",
    "right_side": "RIGHT_SIDE 右侧面",
    "back": "BACK 背面",
    "top": "TOP 顶面",
    "face_closeup": "FACE_CLOSEUP 脸部特写",
    "action": "ACTION 动作姿态",
    "side": "SIDE 侧面",
    "extra": "ACTION 动作姿态",
}

ROLE_ASCII_MAP: Dict[str, str] = {
    "front": "FRONT",
    "left_side": "LEFT_SIDE",
    "right_side": "RIGHT_SIDE",
    "back": "BACK",
    "top": "TOP",
    "face_closeup": "FACE_CLOSEUP",
    "action": "ACTION",
    "side": "SIDE",
    "extra": "ACTION",
}

ROW_SPECS: Dict[Any, Dict[str, Any]] = {
    0: {
        "code": "R00",
        "row": 0,
        "count": 6,
        "grid": (3, 2),
        "aspect": "16:9",
        "layout_en": "3×2 grid (3 columns × 2 rows = 6 frames, row-major)",
        "layout_zh": "16:9 横版 3×2 网格（3列×2行，共 6 帧，从左到右、从上到下排列）",
        "title_zh": "正面坐立呼吸与眨眼待机",
        "desc_en": (
            "front-seated calm idle breathing & gentle eye blink cycle "
            "(c0 open alert -> c1 subtle breath -> c2 half-blink -> c3 peaceful closed-eye blink -> "
            "c4 softly opening eyes -> c5 calm open return), upright stationary body & tail on viewer-right"
        ),
        "desc_zh": (
            "猫咪端正面向正前方乖巧坐立，前爪稳踩地面、尾巴自然贴地微卷在画面右侧，身体保持稳定不晃动，"
            "完成 6 帧轻柔呼吸与自然眨眼循环（第1帧睁眼警觉 → 第2帧轻微吸气 → 第3帧半闭眼 → "
            "第4帧完全闭眼温柔弧线 → 第5帧缓缓睁开 → 第6帧恢复明亮睁眼）"
        ),
    },
    1: {
        "code": "R01",
        "row": 1,
        "count": 8,
        "grid": (4, 2),
        "aspect": "16:9",
        "layout_en": "4×2 grid (4 columns × 2 rows = 8 frames, row-major)",
        "layout_zh": "16:9 横版 4×2 网格（4列×2行，共 8 帧，按行顺序排列）",
        "title_zh": "朝右侧奔跑追黄蝴蝶",
        "desc_en": (
            "lively 8-frame rightward running/galloping cycle facing RIGHT (+X) chasing a small bright yellow "
            "butterfly on the right (gather crouch -> push-off -> full aerial gallop stretch -> playful leap "
            "batting at butterfly -> low dash -> bound -> stride -> landing), uniform character scale"
        ),
        "desc_zh": (
            "猫咪面朝画面右方（+X）欢快奔跑追逐鼻尖右前方的一只明亮小黄蝴蝶，共 8 帧连贯奔跑循环"
            "（蓄力伏低 → 后腿蹬地起跑 → 四肢完全腾空舒展飞奔 → 轻盈跃起挥爪扑蝴蝶 → "
            "落地前冲 → 弹性迈步 → 腾跃追逐 → 轻巧落地衔接第1帧），全程保持体型大小一致"
        ),
    },
    2: {
        "code": "R02",
        "row": 2,
        "count": 8,
        "grid": (4, 2),
        "aspect": "16:9",
        "layout_en": "4×2 grid (4 columns × 2 rows = 8 frames, row-major)",
        "layout_zh": "16:9 横版 4×2 网格（4列×2行，共 8 帧，按行顺序排列）",
        "title_zh": "朝左侧奔跑追黄蝴蝶",
        "desc_en": (
            "lively 8-frame leftward running/galloping cycle facing LEFT (-X) chasing a small bright yellow "
            "butterfly on the left (gather crouch -> push-off -> full aerial gallop stretch -> playful leap "
            "batting at butterfly -> low dash -> bound -> stride -> landing), uniform character scale"
        ),
        "desc_zh": (
            "猫咪面朝画面左方（-X）欢快奔跑追逐左前方的一只明亮小黄蝴蝶，共 8 帧连贯奔跑循环"
            "（蓄力伏低 → 后腿蹬地 → 腾空飞奔舒展 → 跃起扑蝴蝶 → 低身疾冲 → 弹跳迈步 → "
            "轻快跨步 → 落地回环），全程保持体型比例一致"
        ),
    },
    3: {
        "code": "R03",
        "row": 3,
        "count": 4,
        "grid": (2, 2),
        "aspect": "1:1",
        "layout_en": "2×2 grid (2 columns × 2 rows = 4 frames, row-major)",
        "layout_zh": "1:1 正方形 2×2 四宫格（2列×2行，共 4 帧）",
        "title_zh": "乖巧点头微笑问候",
        "desc_en": (
            "polite gentle head nod + smile-blink greeting (BOTH front paws planted on ground, NO paw raise; "
            "c0 upright alert -> c1 slight 5% nod + half-blink -> c2 sweet 8% nod + happy curved closed-eye "
            "blink -> c3 smooth lift back upright), rock-steady seated body"
        ),
        "desc_zh": (
            "猫咪保持正面端坐，两只前爪全程稳踩地面（不要抬爪挥手），完成 4 帧礼貌点头微笑问候："
            "第1帧端正睁眼 → 第2帧轻轻低头约5%并半眯眼 → 第3帧乖巧点头约8%并弯成开心笑眼弧线 → "
            "第4帧平顺抬头恢复明亮睁眼"
        ),
    },
    4: {
        "code": "R04",
        "row": 4,
        "count": 5,
        "grid": (3, 2),
        "aspect": "16:9",
        "layout_en": "3×2 grid with EXACTLY 5 jump frames in slots 1..5 and bottom-right 6th slot 100% EMPTY #00FF00",
        "layout_zh": "16:9 横版 3×2 网格，仅在前 5 格画跳跃动作，右下角第 6 格保持 100% 纯底色留空",
        "title_zh": "自然五阶段跳跃",
        "desc_en": (
            "natural 5-stage jump sequence: (1) coiled low 4-paw crouch -> (2) explosive upward takeoff stretch -> "
            "(3) graceful mid-air apex with paws tucked -> (4) downward descent reaching to land -> "
            "(5) soft 4-paw cushioned landing; slot 6 completely EMPTY #00FF00"
        ),
        "desc_zh": (
            "共 5 帧自然跳跃分解动作（右下第 6 格完全留空不画任何内容）："
            "第1帧四爪低伏蓄力下蹲 → 第2帧前爪高举向上蹬地起跳 → 第3帧空中最高点四爪轻巧收拢腾空 → "
            "第4帧前爪朝下俯冲准备落地 → 第5帧四爪柔和着地缓冲"
        ),
    },
    "R04H": {
        "code": "R04H",
        "row": 4,
        "count": 3,
        "grid": (3, 1),
        "aspect": "16:9",
        "layout_en": "3×1 horizontal strip (3 tall slim frames side-by-side)",
        "layout_zh": "16:9 横版 3×1 横排三格（从左到右并排 3 帧细长竖条姿态）",
        "title_zh": "竖直拎起悬空垂挂摆动",
        "desc_en": (
            "classic ULTRA-SLIM vertical elongated dangling strip as if invisibly lifted by the neck scruff "
            "(facing forward, narrow relaxed torso & dangling hind legs hanging straight down — NEVER sitting, "
            "ABSOLUTELY NO human hand, NO fingers, NO collar, NO leash!): Col 1 straight plumb vertical dangle -> "
            "Col 2 head pinned top-center, lower torso/legs/tail pendulum-swayed viewer-LEFT -> "
            "Col 3 head pinned top-center, lower torso/legs/tail pendulum-swayed viewer-RIGHT"
        ),
        "desc_zh": (
            "猫咪仿佛被无形提起后颈皮一样，呈【细长竖直条状】面向正前方悬空自然垂挂（窄长放松躯干、前爪低垂、"
            "后腿与尾巴笔直下垂，绝不是坐姿，且【严禁画出人手、手指、手臂、项圈或绳子】）："
            "左格笔直竖直垂挂 → 中格头部固定上方、下半身与后腿轻柔向画面左侧摆动 → "
            "右格头部固定上方、下半身与后腿轻柔向画面右侧摆动"
        ),
    },
    5: {
        "code": "R05",
        "row": 5,
        "count": 8,
        "grid": (4, 2),
        "aspect": "16:9",
        "layout_en": "4×2 grid (4 columns × 2 rows = 8 frames, row-major)",
        "layout_zh": "16:9 横版 4×2 网格（4列×2行，共 8 帧，按行顺序排列）",
        "title_zh": "好奇平滑歪头",
        "desc_en": (
            "smooth continuous single-peak puzzled head-tilt loop tilting gradually toward viewer-LEFT "
            "(0°, 4°, 8°, 12°, 15° peak, 11°, 7°, 4° gentle return so c7->c0 wraps seamlessly with ZERO snap; "
            "stationary front-seated body; ABSOLUTELY ZERO ? question mark symbols or bubbles drawn in artwork!)"
        ),
        "desc_zh": (
            "猫咪正面端坐躯干、前爪与右侧尾巴保持纹丝不动，仅头部向画面左侧做平滑单峰好奇歪头循环"
            "（第1至8帧歪头角度依次为 0° → 4° → 8° → 12° → 15°峰值 → 11° → 7° → 4°平顺回正），"
            "【画面中严禁绘制任何问号 ? 符号或对话框气泡】"
        ),
    },
    6: {
        "code": "R06",
        "row": 6,
        "count": 6,
        "grid": (3, 2),
        "aspect": "16:9",
        "layout_en": "3×2 grid (3 columns × 2 rows = 6 frames, row-major)",
        "layout_zh": "16:9 横版 3×2 网格（3列×2行，共 6 帧）",
        "title_zh": "蜷缩趴睡呼吸",
        "desc_en": (
            "cozy curled-up sleeping/resting breathing cycle low on the ground (compact horizontal curled oval "
            "silhouette, eyes peacefully closed, paws tucked, slow calm sleeping breath — NEVER sitting upright, "
            "NEVER waving a paw!)"
        ),
        "desc_zh": (
            "猫咪低伏在地面团成紧凑横向椭圆形安静熟睡（双眼轻闭、爪子收拢、尾巴贴身环绕，绝非端坐或挥爪），"
            "完成 6 帧舒缓均匀的睡眠背部起伏呼吸循环"
        ),
    },
    7: {
        "code": "R07",
        "row": 7,
        "count": 6,
        "grid": (3, 2),
        "aspect": "16:9",
        "layout_en": "3×2 grid (3 columns × 2 rows = 6 frames, row-major)",
        "layout_zh": "16:9 横版 3×2 网格（3列×2行，共 6 帧）",
        "title_zh": "拨弄亮粉毛线球玩耍",
        "desc_en": (
            "lively 6-frame active play batting, rolling, catching, pouncing, and cradling a crisp bright pink "
            "wound yarn ball on the floor (dynamic paw interaction on every frame, uniform character scale)"
        ),
        "desc_zh": (
            "猫咪在地面活泼玩耍一颗轮廓清晰的亮粉色毛线球，共 6 帧连贯互动："
            "第1帧俯身抬爪准备拍球 → 第2帧伸爪向前拨动粉毛线球 → 第3帧前倾轻拍滚动的毛线球 → "
            "第4帧低身双手抱住毛线球 → 第5帧开心微跃翘尾抱球 → 第6帧顺势起身护球准备下一轮拨弄"
        ),
    },
    8: {
        "code": "R08",
        "row": 8,
        "count": 6,
        "grid": (3, 2),
        "aspect": "16:9",
        "layout_en": "3×2 grid (3 columns × 2 rows = 6 frames, row-major)",
        "layout_zh": "16:9 横版 3×2 网格（3列×2行，共 6 帧）",
        "title_zh": "端坐低头专注阅读",
        "desc_en": (
            "calm attentive front-seated downward reading & gentle blink cycle matching Image #1's EXACT seated "
            "orientation (chest/paws & viewer-right haunch/tail on the SAME side as Image #1 — NEVER mirror torso, "
            "NEVER back view; head gently bowed reading attentively with a soft mid-sequence blink)"
        ),
        "desc_zh": (
            "猫咪保持与基准图完全一致的正面端坐朝向与右侧卷尾位置（严禁左右镜像翻转躯干，严禁画成背影），"
            "视线温和略微向下专注阅读，并在中间帧伴随一次轻柔眨眼，共 6 帧平滑循环"
        ),
    },
    9: {
        "code": "R09",
        "row": 9,
        "count": 8,
        "grid": (4, 2),
        "aspect": "16:9",
        "layout_en": "4×2 grid (4 columns × 2 rows = 8 frames, row-major)",
        "layout_zh": "16:9 横版 4×2 网格（4列×2行，共 8 帧，按行顺序排列）",
        "title_zh": "右半圆八方向注视（0°..157.5°）",
        "desc_en": (
            "clockwise right-semicircle compass head-turn with rock-steady front-seated body & viewer-right tail "
            "(Top row: 0° straight UP, 22.5° UP-R, 45° UPPER-R, 67.5° R-UP; Bottom row: 90° crisp RIGHT profile "
            "head, 112.5° R-DN, 135° LOWER-R, 157.5° DN-R — NEVER side-walking body!)"
        ),
        "desc_zh": (
            "猫咪正面端坐的躯干、前爪与右侧尾巴全程保持静止朝前（严禁把身体画成侧身行走），仅头部与视线按顺时针"
            "右半圆依次转向 8 个角度：上排为 0°正上抬头、22.5°上偏右、45°右上方、67.5°右偏上；"
            "下排为 90°正右侧脸、112.5°右偏下、135°右下方、157.5°下偏右"
        ),
    },
    10: {
        "code": "R10",
        "row": 10,
        "count": 8,
        "grid": (4, 2),
        "aspect": "16:9",
        "layout_en": "4×2 grid (4 columns × 2 rows = 8 frames, row-major)",
        "layout_zh": "16:9 横版 4×2 网格（4列×2行，共 8 帧，按行顺序排列）",
        "title_zh": "左半圆八方向注视（180°..337.5°）",
        "desc_en": (
            "clockwise left-semicircle compass head-turn with rock-steady front-seated body & viewer-right tail "
            "(Top row: 180° straight DOWN, 202.5° DN-L, 225° LOWER-L, 247.5° L-DN; Bottom row: 270° crisp LEFT "
            "profile head, 292.5° L-UP, 315° UPPER-L, 337.5° UP-L — NEVER side-walking body!)"
        ),
        "desc_zh": (
            "猫咪正面端坐的躯干、前爪与右侧尾巴全程保持静止朝前（严禁把身体画成侧身行走），仅头部与视线按顺时针"
            "左半圆依次转向 8 个角度：上排为 180°正下低头、202.5°下偏左、225°左下方、247.5°左偏下；"
            "下排为 270°正左侧脸、292.5°左偏上、315°左上方、337.5°上偏左"
        ),
    },
}

COMMON_SHEET_RULES_EN = "\n".join([
    "- Background: **100% pure flat solid `#00FF00` (RGB 0,255,0) chroma-key green** across the entire canvas.",
    "- Cleanliness: **ZERO grid lines, ZERO borders/boxes, ZERO text labels/numbers, ZERO floor shadows, ZERO white sticker outlines/halos**.",
    "- Eye Color Protection: NEVER paint any eyes, pupils, or markings in neon `#00FF00` green; keep green/olive/yellow-green eyes muted warm olive/sage so chroma-keying protects them 100%.",
    "- Spacing: Leave generous empty `#00FF00` green gutters between every frame so ears, paws, props, and tails NEVER touch or cross into neighboring slots.",
    "- Style Lock: Every single frame MUST match Image #1's EXACT 2D illustration style, lineart thickness, shading texture, facial proportions, eye style, and markings.",
])


# ---------------------------------------------------------------------------
# Errors & Logging Helpers
# ---------------------------------------------------------------------------


class PipelineError(RuntimeError):
    def __init__(self, code: str, message: str) -> None:
        super().__init__(message)
        self.code = code
        self.message = message


def log_err(*args: Any) -> None:
    print("[cartoon_pipeline]", *args, file=sys.stderr, flush=True)


def cfg_get(cfg: Dict[str, Any], *keys: str, default: Any = None) -> Any:
    for k in keys:
        if k in cfg and cfg[k] is not None:
            return cfg[k]
    return default


def atomic_write_bytes(target_path: Path, data: bytes) -> None:
    target_path.parent.mkdir(parents=True, exist_ok=True)
    fd, tmp_name = tempfile.mkstemp(prefix=f".{target_path.name}.", suffix=".tmp", dir=str(target_path.parent))
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(data)
            f.flush()
            os.fsync(f.fileno())
        os.replace(tmp_name, str(target_path))
    except Exception:
        try:
            os.unlink(tmp_name)
        except OSError:
            pass
        raise


def atomic_write_text(target_path: Path, text: str) -> None:
    atomic_write_bytes(target_path, text.encode("utf-8"))


def atomic_write_json(target_path: Path, payload: Any) -> None:
    atomic_write_text(target_path, json.dumps(payload, ensure_ascii=False, indent=2) + "\n")


def atomic_save_image(im: Image.Image, target_path: Path, fmt: Optional[str] = None) -> None:
    ext = target_path.suffix.lower()
    use_fmt = fmt or ("WEBP" if ext == ".webp" else "PNG")
    buf = io.BytesIO()
    if use_fmt == "WEBP":
        im.save(buf, format="WEBP", lossless=True, quality=95)
    else:
        im.save(buf, format="PNG")
    atomic_write_bytes(target_path, buf.getvalue())


def sanitize_slug(raw: str, fallback: str = "cat") -> str:
    cleaned = re.sub(r"[^\w\u4e00-\u9fff-]+", "-", (raw or "").strip()).strip("-").lower()
    return cleaned[:32] if cleaned else fallback


def decode_data_url_or_b64(raw: str) -> Tuple[bytes, str]:
    s = (raw or "").strip()
    if not s:
        raise PipelineError("MISSING_IMAGE", "传入的图像数据为空。")
    mime = "image/png"
    if s.startswith("data:"):
        comma = s.find(",")
        if comma < 0:
            raise PipelineError("INVALID_DATA_URL", "图像 DataURL 格式不合法。")
        header = s[5:comma]
        s = s[comma + 1:]
        semi = header.find(";")
        if semi > 0:
            mime = header[:semi].strip().lower() or mime
        elif header:
            mime = header.strip().lower()
    s_clean = re.sub(r"\s+", "", s)
    try:
        raw_bytes = base64.b64decode(s_clean, validate=False)
    except Exception as exc:
        raise PipelineError("INVALID_BASE64", f"图像 Base64 解码失败：{exc}") from exc
    if not raw_bytes:
        raise PipelineError("EMPTY_IMAGE", "解码后的图像字节为空。")
    ext_map = {
        "image/png": ".png",
        "image/jpeg": ".jpg",
        "image/jpg": ".jpg",
        "image/webp": ".webp",
    }
    return raw_bytes, ext_map.get(mime, ".png")


def image_to_data_url(im: Image.Image, max_dim: Optional[int] = None) -> str:
    work = im
    if max_dim and max(work.width, work.height) > max_dim:
        scale = max_dim / float(max(work.width, work.height))
        nw = max(1, int(round(work.width * scale)))
        nh = max(1, int(round(work.height * scale)))
        if work.mode == "RGBA":
            work = _fallback_resize_rgba_clean(work, (nw, nh))
        else:
            work = work.resize((nw, nh), Image.Resampling.LANCZOS)
    buf = io.BytesIO()
    work.save(buf, format="PNG")
    b64 = base64.b64encode(buf.getvalue()).decode("ascii")
    return f"data:image/png;base64,{b64}"


def file_to_preview_data_url(img_path: Path, max_dim: int = 512) -> str:
    with Image.open(img_path) as im:
        im.load()
        mode_im = im.convert("RGBA") if im.mode in ("RGBA", "LA", "P") else im.convert("RGB")
        return image_to_data_url(mode_im, max_dim=max_dim)


def resolve_row_spec(row: Any = None, row_code: str = "") -> Dict[str, Any]:
    code = str(row_code or "").strip().upper()
    if code == "R04H":
        return ROW_SPECS["R04H"]
    if code.startswith("R") and code[1:].isdigit():
        idx = int(code[1:])
        if idx in ROW_SPECS:
            return ROW_SPECS[idx]
    if row is not None and str(row).strip() != "":
        s_row = str(row).strip().upper()
        if s_row == "R04H":
            return ROW_SPECS["R04H"]
        try:
            idx = int(s_row.lstrip("R") if s_row.startswith("R") else s_row)
            if idx in ROW_SPECS:
                return ROW_SPECS[idx]
        except ValueError:
            pass
    return ROW_SPECS[0]


# ---------------------------------------------------------------------------
# Fallback Computer Vision Functions & Dynamic `photo-synthesizer.py` Bridge
# ---------------------------------------------------------------------------


def _fallback_resize_rgba_clean(im_rgba: Image.Image, size: Tuple[int, int]) -> Image.Image:
    tw, th = max(1, int(size[0])), max(1, int(size[1]))
    rgba = im_rgba.convert("RGBA")
    if rgba.size == (tw, th):
        return rgba.copy()
    arr = np.array(rgba, dtype=np.float32)
    alpha = arr[:, :, 3:4] / 255.0
    premul_rgb = np.clip(np.round(arr[:, :, :3] * alpha), 0, 255).astype(np.uint8)
    alpha_u8 = np.clip(np.round(arr[:, :, 3]), 0, 255).astype(np.uint8)

    rgb_rs = np.array(Image.fromarray(premul_rgb, "RGB").resize((tw, th), Image.Resampling.LANCZOS), dtype=np.float32)
    a_rs = np.array(Image.fromarray(alpha_u8, "L").resize((tw, th), Image.Resampling.LANCZOS), dtype=np.float32)

    denom = np.maximum(a_rs[:, :, None] / 255.0, 1e-4)
    unpremul = np.where(a_rs[:, :, None] > 2.0, np.clip(rgb_rs / denom, 0.0, 255.0), 0.0)
    out = np.zeros((th, tw, 4), dtype=np.uint8)
    out[:, :, :3] = np.round(unpremul).astype(np.uint8)
    out[:, :, 3] = np.where(a_rs > 2.0, np.round(a_rs), 0.0).astype(np.uint8)
    return Image.fromarray(out, "RGBA")


def _fallback_sample_border_background(arr_raw: np.ndarray) -> Tuple[bool, np.ndarray, float, str]:
    if arr_raw.ndim == 2:
        arr = np.stack([arr_raw, arr_raw, arr_raw, np.full_like(arr_raw, 255)], axis=-1)
    elif arr_raw.shape[2] == 3:
        arr = np.concatenate([arr_raw, np.full((*arr_raw.shape[:2], 1), 255, dtype=np.uint8)], axis=-1)
    else:
        arr = arr_raw
    h, w = arr.shape[:2]
    bw = max(2, min(8, min(h, w) // 24))
    top = arr[:bw, :, :].reshape(-1, 4)
    bot = arr[max(0, h - bw):, :, :].reshape(-1, 4)
    left = arr[:, :bw, :].reshape(-1, 4)
    right = arr[:, max(0, w - bw):, :].reshape(-1, 4)
    border = np.concatenate([top, bot, left, right], axis=0)

    if border.size == 0:
        return False, np.array([255.0, 255.0, 255.0], dtype=np.float32), 0.0, "white"

    trans_ratio = float(np.mean(border[:, 3] < 32))
    if trans_ratio >= 0.45:
        return True, np.array([0.0, 0.0, 0.0], dtype=np.float32), 0.0, "transparent"

    opaque = border[border[:, 3] >= 128]
    if len(opaque) == 0:
        opaque = border
    rgb = opaque[:, :3].astype(np.float32)
    bg_rgb = np.median(rgb, axis=0).astype(np.float32)
    dists = np.linalg.norm(rgb - bg_rgb[None, :], axis=1)
    p90 = float(np.percentile(dists, 90)) if len(dists) > 0 else 0.0

    r_m, g_m, b_m = float(bg_rgb[0]), float(bg_rgb[1]), float(bg_rgb[2])
    if g_m >= 140.0 and (g_m - max(r_m, b_m)) >= 50.0:
        bg_kind = "green"
    elif min(r_m, g_m, b_m) >= 212.0 and p90 <= 40.0:
        bg_kind = "white"
    elif p90 <= 42.0:
        bg_kind = "solid"
    else:
        bg_kind = "complex"
    return False, bg_rgb, p90, bg_kind


def _fallback_chroma_matte_green_safe(rgba: Image.Image, keep_yellow_butterfly: bool = False) -> np.ndarray:
    arr = np.array(rgba.convert("RGBA"), dtype=np.uint8)
    r = arr[:, :, 0].astype(np.float32)
    g = arr[:, :, 1].astype(np.float32)
    b = arr[:, :, 2].astype(np.float32)
    a = arr[:, :, 3].astype(np.float32)

    _, bg_rgb, p90, _ = _fallback_sample_border_background(arr)
    if float(bg_rgb[1]) < 120.0:
        bg_rgb = np.array([0.0, 255.0, 0.0], dtype=np.float32)

    dist_bg = np.sqrt((r - bg_rgb[0]) ** 2 + (g - bg_rgb[1]) ** 2 + (b - bg_rgb[2]) ** 2)
    max_rb = np.maximum(r, b)
    green_excess = g - max_rb

    # Protect warm olive/sage cat eyes and warm yellow butterfly props
    protected_olive = (r >= 72.0) & ((g - r) <= 82.0) & (dist_bg >= 72.0)
    if keep_yellow_butterfly:
        protected_yellow = (r >= 170.0) & (g >= 145.0) & (b <= 140.0) & ((r - b) >= 60.0)
    else:
        protected_yellow = np.zeros(r.shape, dtype=bool)
    protected = protected_olive | protected_yellow

    tol = max(58.0, min(95.0, p90 * 1.8 + 48.0))
    cand_green = ((dist_bg <= tol) | ((g >= 145.0) & (green_excess >= 62.0) & (r <= 135.0) & (b <= 135.0))) & (~protected)

    # Border floodfill + pure neon interior holes (between legs/tail)
    seed = np.zeros_like(cand_green)
    seed[0, :] = cand_green[0, :]
    seed[-1, :] = cand_green[-1, :]
    seed[:, 0] = cand_green[:, 0]
    seed[:, -1] = cand_green[:, -1]
    border_green = ndi.binary_propagation(seed, mask=cand_green)
    pure_neon_hole = (dist_bg <= min(56.0, tol * 0.8)) & (g >= 175.0) & (green_excess >= 85.0) & (~protected)
    bg_mask = border_green | pure_neon_hole

    # Anti-aliased soft boundary & green spill suppression
    boundary = ndi.binary_dilation(bg_mask, iterations=2) & (~bg_mask) & (~protected)
    out = arr.copy()
    new_a = a.copy()
    new_a[bg_mask] = 0.0

    if np.any(boundary):
        ramp = np.clip((green_excess[boundary] - 18.0) / 68.0, 0.0, 1.0)
        new_a[boundary] = a[boundary] * (1.0 - 0.85 * ramp)
        despill_g = np.minimum(g[boundary], max_rb[boundary] * 0.94 + g[boundary] * 0.06)
        out[:, :, 1][boundary] = np.clip(np.round(despill_g), 0, 255).astype(np.uint8)

    out[:, :, 3] = np.where(new_a <= 10.0, 0, np.clip(np.round(new_a), 0, 255)).astype(np.uint8)
    out[out[:, :, 3] == 0] = 0
    return out


def _fallback_strip_grid_divider_bars_arr(arr: np.ndarray) -> np.ndarray:
    if arr.ndim != 3 or arr.shape[2] != 4:
        return arr
    out = arr.copy()
    h, w = out.shape[:2]
    if h < 64 or w < 64:
        return out
    fg = out[:, :, 3] > 16

    # Detect thin full-width horizontal divider bars (<= 10px thick, >= 80% span) isolated in low-density bands
    row_ratio = fg.mean(axis=1)
    y = 0
    while y < h:
        if row_ratio[y] >= 0.80:
            y1 = y + 1
            while y1 < h and row_ratio[y1] >= 0.72:
                y1 += 1
            thickness = y1 - y
            if thickness <= max(10, h // 90):
                above = float(row_ratio[max(0, y - 6):y].mean()) if y > 0 else 0.0
                below = float(row_ratio[y1:min(h, y1 + 6)].mean()) if y1 < h else 0.0
                if above <= 0.22 and below <= 0.22:
                    out[y:y1, :, :] = 0
            y = y1
        else:
            y += 1

    # Detect thin full-height vertical divider bars
    fg = out[:, :, 3] > 16
    col_ratio = fg.mean(axis=0)
    x = 0
    while x < w:
        if col_ratio[x] >= 0.80:
            x1 = x + 1
            while x1 < w and col_ratio[x1] >= 0.72:
                x1 += 1
            thickness = x1 - x
            if thickness <= max(10, w // 90):
                left_r = float(col_ratio[max(0, x - 6):x].mean()) if x > 0 else 0.0
                right_r = float(col_ratio[x1:min(w, x1 + 6)].mean()) if x1 < w else 0.0
                if left_r <= 0.22 and right_r <= 0.22:
                    out[:, x:x1, :] = 0
            x = x1
        else:
            x += 1
    return out


def _fallback_adaptive_remove_background(
    rgba: Image.Image,
    orig_path: Optional[Path] = None,
    allow_multiple: bool = True,
) -> Image.Image:
    _ = (orig_path, allow_multiple)
    im = rgba.convert("RGBA")
    arr = np.array(im, dtype=np.uint8)
    is_trans, bg_rgb, p90, bg_kind = _fallback_sample_border_background(arr)
    if is_trans:
        arr[arr[:, :, 3] <= 10] = 0
        return Image.fromarray(arr, "RGBA")
    if bg_kind == "green":
        matted = _fallback_chroma_matte_green_safe(im, keep_yellow_butterfly=False)
        matted = _fallback_strip_grid_divider_bars_arr(matted)
        return Image.fromarray(matted, "RGBA")

    rgb = arr[:, :, :3].astype(np.float32)
    dist = np.linalg.norm(rgb - bg_rgb[None, None, :], axis=2)
    tol = float(np.clip(max(20.0, p90 * 1.75 + 12.0), 20.0, 54.0))
    cand = (dist <= tol) & (arr[:, :, 3] > 0)

    seed = np.zeros_like(cand)
    seed[0, :] = cand[0, :]
    seed[-1, :] = cand[-1, :]
    seed[:, 0] = cand[:, 0]
    seed[:, -1] = cand[:, -1]
    bg_mask = ndi.binary_propagation(seed, mask=cand)

    boundary = ndi.binary_dilation(bg_mask, iterations=1) & (~bg_mask)
    out = arr.copy()
    new_a = out[:, :, 3].astype(np.float32)
    new_a[bg_mask] = 0.0
    if np.any(boundary):
        soft = np.clip((dist[boundary] - tol * 0.65) / max(8.0, tol * 0.75), 0.0, 1.0)
        new_a[boundary] = new_a[boundary] * soft
    out[:, :, 3] = np.where(new_a <= 12.0, 0, np.clip(np.round(new_a), 0, 255)).astype(np.uint8)
    out[out[:, :, 3] == 0] = 0
    out = _fallback_strip_grid_divider_bars_arr(out)
    return Image.fromarray(out, "RGBA")


def _fallback_filter_isolated_noise(im_rgba: Image.Image) -> Image.Image:
    arr = np.array(im_rgba.convert("RGBA"), dtype=np.uint8)
    mask = arr[:, :, 3] > 16
    if not np.any(mask):
        return Image.fromarray(arr, "RGBA")
    lab, num = ndi.label(mask, structure=np.ones((3, 3), dtype=int))
    if num <= 1:
        arr[arr[:, :, 3] <= 10] = 0
        return Image.fromarray(arr, "RGBA")
    sizes = np.bincount(lab.ravel())
    sizes[0] = 0
    max_area = int(sizes.max())
    min_keep = max(20, int(max_area * 0.0015))
    major_mask = np.isin(lab, np.where(sizes >= max(60, int(max_area * 0.015)))[0])
    near_major = ndi.binary_dilation(major_mask, iterations=8) if np.any(major_mask) else mask

    keep_ids = [
        cid for cid in range(1, num + 1)
        if int(sizes[cid]) >= min_keep and (int(sizes[cid]) >= max(48, min_keep * 2) or np.any(near_major & (lab == cid)))
    ]
    if not keep_ids:
        keep_ids = [int(np.argmax(sizes))]
    keep_mask = np.isin(lab, keep_ids)
    # Include anti-aliased fringe around kept components
    keep_dilated = ndi.binary_dilation(keep_mask, iterations=1)
    arr[~keep_dilated] = 0
    return Image.fromarray(arr, "RGBA")


def _fallback_has_visible_foreground(im_rgba: Image.Image, min_pixels: int = 64) -> bool:
    if im_rgba is None:
        return False
    arr = np.array(im_rgba.convert("RGBA"), dtype=np.uint8)
    return int((arr[:, :, 3] > 16).sum()) >= int(min_pixels)


def _fallback_crop_tight(im_rgba: Image.Image) -> Image.Image:
    rgba = im_rgba.convert("RGBA")
    arr = np.array(rgba, dtype=np.uint8)
    ys, xs = np.where(arr[:, :, 3] > 14)
    if len(xs) == 0:
        return rgba
    x0, x1 = int(xs.min()), int(xs.max()) + 1
    y0, y1 = int(ys.min()), int(ys.max()) + 1
    return rgba.crop((x0, y0, x1, y1))


def _fallback_cell_bbox(cell_im: Image.Image) -> Tuple[int, int, int, int]:
    arr = np.array(cell_im.convert("RGBA"), dtype=np.uint8)
    ys, xs = np.where(arr[:, :, 3] > 16)
    if len(xs) == 0:
        return (0, 0, cell_im.width, cell_im.height)
    return (int(xs.min()), int(ys.min()), int(xs.max()) + 1, int(ys.max()) + 1)


def _fallback_looks_like_multi_figure_collage(im_rgba: Image.Image) -> bool:
    arr = np.array(im_rgba.convert("RGBA"), dtype=np.uint8)
    mask = arr[:, :, 3] > 16
    total = int(mask.sum())
    if total < 240:
        return False
    lab, num = ndi.label(mask, structure=np.ones((3, 3), dtype=int))
    if num < 2:
        return False
    sizes = np.bincount(lab.ravel())
    sizes[0] = 0
    max_a = int(sizes.max())
    major = [cid for cid in range(1, num + 1) if int(sizes[cid]) >= max(120, int(max_a * 0.16))]
    if len(major) < 2:
        return False
    slices = ndi.find_objects(lab)
    centers = []
    for cid in major:
        sl = slices[cid - 1]
        if sl is None:
            continue
        cy = 0.5 * (sl[0].start + sl[0].stop)
        cx = 0.5 * (sl[1].start + sl[1].stop)
        centers.append((cx, cy))
    h, w = mask.shape
    span = max(1.0, float(max(h, w)))
    for i in range(len(centers)):
        for j in range(i + 1, len(centers)):
            dist = math.hypot(centers[i][0] - centers[j][0], centers[i][1] - centers[j][1])
            if dist >= 0.24 * span:
                return True
    return False


def _fallback_split_combined_views(im_rgba: Image.Image) -> List[Image.Image]:
    rgba = im_rgba.convert("RGBA")
    arr = np.array(rgba, dtype=np.uint8)
    mask = arr[:, :, 3] > 16
    total = int(mask.sum())
    if total < 100:
        return [_fallback_crop_tight(rgba)] if total > 0 else []

    lab, num = ndi.label(mask, structure=np.ones((3, 3), dtype=int))
    if num <= 1:
        return [_fallback_crop_tight(rgba)]
    sizes = np.bincount(lab.ravel())
    sizes[0] = 0
    max_a = int(sizes.max())
    major = [cid for cid in range(1, num + 1) if int(sizes[cid]) >= max(90, int(max_a * 0.10))]
    if len(major) <= 1:
        return [_fallback_crop_tight(rgba)]

    major.sort(key=lambda cid: int(sizes[cid]), reverse=True)
    major = major[:12]
    h, w = mask.shape
    ds = 2 if max(h, w) >= 640 else 1
    seed_masks = [(lab == cid) for cid in major]
    dist_stack = np.stack([ndi.distance_transform_edt(~m[::ds, ::ds]) for m in seed_masks], axis=0)
    max_frag_d = max(36.0, 0.12 * max(h, w)) / ds

    clusters = [m.copy() for m in seed_masks]
    seed_set = set(major)
    slices = ndi.find_objects(lab)
    for cid in range(1, num + 1):
        if cid in seed_set:
            continue
        sl = slices[cid - 1]
        if sl is None:
            continue
        sub = lab[sl] == cid
        fy, fx = np.where(sub)
        if len(fy) == 0:
            continue
        ny = np.clip((sl[0].start + fy) // ds, 0, dist_stack.shape[1] - 1)
        nx = np.clip((sl[1].start + fx) // ds, 0, dist_stack.shape[2] - 1)
        dists = [float(dist_stack[k, ny, nx].min()) for k in range(len(major))]
        best_k = int(np.argmin(dists))
        if dists[best_k] <= max_frag_d:
            clusters[best_k][sl] |= sub

    items: List[Tuple[float, float, Image.Image]] = []
    row_bucket = max(24.0, h * 0.25)
    for cmask in clusters:
        ys, xs = np.where(cmask)
        if len(xs) < 60:
            continue
        cy = float(ys.mean())
        cx = float(xs.mean())
        piece_arr = np.where(ndi.binary_dilation(cmask, iterations=1)[:, :, None], arr, 0).astype(np.uint8)
        items.append((round(cy / row_bucket), cx, _fallback_crop_tight(Image.fromarray(piece_arr, "RGBA"))))
    items.sort(key=lambda t: (t[0], t[1]))
    return [it[2] for it in items] if items else [_fallback_crop_tight(rgba)]


def _fallback_isolate_top_left_figure(im_rgba: Image.Image) -> Image.Image:
    pieces = _fallback_split_combined_views(im_rgba)
    if len(pieces) <= 1:
        return _fallback_crop_tight(im_rgba)
    arr = np.array(im_rgba.convert("RGBA"), dtype=np.uint8)
    mask = arr[:, :, 3] > 16
    lab, num = ndi.label(mask, structure=np.ones((3, 3), dtype=int))
    sizes = np.bincount(lab.ravel())
    sizes[0] = 0
    max_a = int(sizes.max()) if len(sizes) > 1 else 0
    major = [cid for cid in range(1, num + 1) if int(sizes[cid]) >= max(90, int(max_a * 0.12))]
    if not major:
        return pieces[0]
    slices = ndi.find_objects(lab)
    best_cid = min(
        major,
        key=lambda cid: math.hypot(
            0.5 * (slices[cid - 1][1].start + slices[cid - 1][1].stop),
            0.5 * (slices[cid - 1][0].start + slices[cid - 1][0].stop),
        ),
    )
    cmask = ndi.binary_dilation(lab == best_cid, iterations=2)
    out = np.where(cmask[:, :, None], arr, 0).astype(np.uint8)
    return _fallback_crop_tight(Image.fromarray(out, "RGBA"))


def _fallback_detect_side_faces_right(im_rgba: Image.Image) -> bool:
    cropped = _fallback_crop_tight(im_rgba)
    arr = np.array(cropped, dtype=np.uint8)
    fg = arr[:, :, 3] > 16
    h, w = fg.shape
    if h < 8 or w < 8:
        return True
    # Upper-body head bulk sits on the facing side, while thin raised tail has much smaller horizontal thickness
    upper = fg[: max(2, int(h * 0.58)), :]
    mid_x = w // 2
    left_mass = float(upper[:, :mid_x].sum())
    right_mass = float(upper[:, mid_x:].sum())
    return right_mass >= left_mass


def _fallback_normalize_view_cell(
    sp: Image.Image,
    cell_size: Tuple[int, int] = (CELL_W, CELL_H),
    baseline_y: int = 196,
    max_w_pad: int = 14,
    max_h_pad: int = 18,
) -> Image.Image:
    cw, ch = cell_size
    tight = _fallback_crop_tight(sp.convert("RGBA"))
    if not _fallback_has_visible_foreground(tight, min_pixels=12):
        return Image.new("RGBA", (cw, ch), (0, 0, 0, 0))
    avail_w = max(16, cw - max_w_pad * 2)
    avail_h = max(16, min(baseline_y - 8, ch - max_h_pad))
    scale = min(avail_w / float(max(1, tight.width)), avail_h / float(max(1, tight.height)))
    nw = max(1, int(round(tight.width * scale)))
    nh = max(1, int(round(tight.height * scale)))
    resized = _fallback_resize_rgba_clean(tight, (nw, nh))
    canvas = Image.new("RGBA", (cw, ch), (0, 0, 0, 0))
    px = (cw - nw) // 2
    py = max(2, min(ch - nh, baseline_y - nh))
    canvas.alpha_composite(resized, (px, py))
    return canvas


def _fallback_articulate_cell(
    cell_im: Image.Image,
    angle_deg: float = 0.0,
    head_dx: float = 0.0,
    waist_frac: float = 0.47,
    neck_frac: float = 0.26,
    bottom_excl: int = 200,
) -> Image.Image:
    _ = (neck_frac, bottom_excl)
    rgba = cell_im.convert("RGBA")
    if abs(angle_deg) < 0.05 and abs(head_dx) < 0.05:
        return rgba.copy()
    x0, y0, x1, y1 = _fallback_cell_bbox(rgba)
    cx = 0.5 * (x0 + x1)
    pivot_y = y0 + waist_frac * max(1.0, float(y1 - y0))
    rotated = rgba.rotate(
        -float(angle_deg),
        resample=Image.Resampling.BICUBIC,
        expand=False,
        center=(cx, pivot_y),
    )
    if abs(head_dx) >= 0.2:
        dx = int(round(head_dx))
        shifted = Image.new("RGBA", rgba.size, (0, 0, 0, 0))
        shifted.alpha_composite(rotated, (dx, 0))
        rotated = shifted

    base_arr = np.array(rgba, dtype=np.float32)
    rot_arr = np.array(rotated, dtype=np.float32)
    h = rgba.height
    ys = np.arange(h, dtype=np.float32)[:, None, None]
    band_half = max(6.0, 0.08 * max(1.0, float(y1 - y0)))
    weight_rot = np.clip((pivot_y + band_half - ys) / (2.0 * band_half), 0.0, 1.0)
    blended = np.clip(np.round(rot_arr * weight_rot + base_arr * (1.0 - weight_rot)), 0, 255).astype(np.uint8)
    return Image.fromarray(blended, "RGBA")


class SynthBridge:
    """Safe dynamic wrapper around `photo-synthesizer.py` with `hasattr` guards and clean CV fallbacks."""

    def __init__(self, config: Optional[Dict[str, Any]] = None) -> None:
        self.mod: Optional[Any] = None
        self.mod_path: str = ""
        self._load_module(config or {})

    def _load_module(self, config: Dict[str, Any]) -> None:
        explicit = str(cfg_get(config, "synthesizer_path", "synthesizerPath", default="") or "").strip()
        env_p = os.environ.get("MEOWPET_SYNTHESIZER_PATH", "").strip()
        here = Path(__file__).resolve().parent
        candidates = [
            Path(explicit) if explicit else None,
            Path(env_p) if env_p else None,
            here / "photo-synthesizer.py",
            here / "photo_synthesizer.py",
        ]
        for cand in candidates:
            if cand is None or not cand.is_file():
                continue
            try:
                spec = importlib.util.spec_from_file_location("meowpet_photo_synthesizer", str(cand))
                if spec and spec.loader:
                    mod = importlib.util.module_from_spec(spec)
                    sys.modules["meowpet_photo_synthesizer"] = mod
                    spec.loader.exec_module(mod)
                    self.mod = mod
                    self.mod_path = str(cand.resolve())
                    log_err(f"Loaded photo-synthesizer from {self.mod_path}")
                    return
            except Exception as exc:
                log_err(f"Warning: failed loading synthesizer {cand}: {exc}")

    @property
    def cell_w(self) -> int:
        if self.mod is not None and hasattr(self.mod, "CELL_W"):
            return int(getattr(self.mod, "CELL_W"))
        return CELL_W

    @property
    def cell_h(self) -> int:
        if self.mod is not None and hasattr(self.mod, "CELL_H"):
            return int(getattr(self.mod, "CELL_H"))
        return CELL_H

    def _call_or_fallback(self, attr: str, fallback_fn: Callable[..., Any], *args: Any, **kwargs: Any) -> Any:
        if self.mod is not None and hasattr(self.mod, attr):
            fn = getattr(self.mod, attr)
            if callable(fn):
                try:
                    return fn(*args, **kwargs)
                except Exception as exc:
                    log_err(f"Fallback on {attr} after error: {exc}")
        return fallback_fn(*args, **kwargs)

    def _sample_border_background(self, arr_raw: np.ndarray) -> Tuple[bool, np.ndarray, float, str]:
        return self._call_or_fallback("_sample_border_background", _fallback_sample_border_background, arr_raw)

    def chroma_matte_green_safe(self, rgba: Image.Image, keep_yellow_butterfly: bool = False) -> np.ndarray:
        res = self._call_or_fallback(
            "chroma_matte_green_safe",
            _fallback_chroma_matte_green_safe,
            rgba,
            keep_yellow_butterfly=keep_yellow_butterfly,
        )
        if isinstance(res, Image.Image):
            return np.array(res.convert("RGBA"), dtype=np.uint8)
        return np.asarray(res, dtype=np.uint8)

    def _strip_grid_divider_bars_arr(self, arr: np.ndarray) -> np.ndarray:
        res = self._call_or_fallback("_strip_grid_divider_bars_arr", _fallback_strip_grid_divider_bars_arr, arr)
        if isinstance(res, Image.Image):
            return np.array(res.convert("RGBA"), dtype=np.uint8)
        return np.asarray(res, dtype=np.uint8)

    def adaptive_remove_background(
        self,
        rgba: Image.Image,
        orig_path: Optional[Path] = None,
        allow_multiple: bool = True,
    ) -> Image.Image:
        res = self._call_or_fallback(
            "adaptive_remove_background",
            _fallback_adaptive_remove_background,
            rgba,
            orig_path=orig_path,
            allow_multiple=allow_multiple,
        )
        if isinstance(res, np.ndarray):
            return Image.fromarray(res, "RGBA")
        return res.convert("RGBA")

    def filter_isolated_noise(self, im_rgba: Image.Image) -> Image.Image:
        res = self._call_or_fallback("filter_isolated_noise", _fallback_filter_isolated_noise, im_rgba)
        if isinstance(res, np.ndarray):
            return Image.fromarray(res, "RGBA")
        return res.convert("RGBA")

    def _has_visible_foreground(self, im_rgba: Image.Image, min_pixels: int = 64) -> bool:
        return bool(self._call_or_fallback("_has_visible_foreground", _fallback_has_visible_foreground, im_rgba, min_pixels=min_pixels))

    def _crop_tight(self, im_rgba: Image.Image) -> Image.Image:
        return self._call_or_fallback("_crop_tight", _fallback_crop_tight, im_rgba)

    def _split_combined_views(self, im_rgba: Image.Image) -> List[Image.Image]:
        return list(self._call_or_fallback("_split_combined_views", _fallback_split_combined_views, im_rgba))

    def _looks_like_multi_figure_collage(self, im_rgba: Image.Image) -> bool:
        return bool(self._call_or_fallback("_looks_like_multi_figure_collage", _fallback_looks_like_multi_figure_collage, im_rgba))

    def _isolate_top_left_figure(self, im_rgba: Image.Image) -> Image.Image:
        return self._call_or_fallback("_isolate_top_left_figure", _fallback_isolate_top_left_figure, im_rgba)

    def detect_side_faces_right(self, im_rgba: Image.Image) -> bool:
        return bool(self._call_or_fallback("detect_side_faces_right", _fallback_detect_side_faces_right, im_rgba))

    def normalize_view_cell(self, sp: Image.Image) -> Image.Image:
        return self._call_or_fallback("normalize_view_cell", _fallback_normalize_view_cell, sp)

    def _cell_bbox(self, cell_im: Image.Image) -> Tuple[int, int, int, int]:
        return tuple(self._call_or_fallback("_cell_bbox", _fallback_cell_bbox, cell_im))  # type: ignore[return-value]

    def _articulate_cell(
        self,
        cell_im: Image.Image,
        angle_deg: float = 0.0,
        head_dx: float = 0.0,
        waist_frac: float = 0.47,
        neck_frac: float = 0.26,
        bottom_excl: int = 200,
    ) -> Image.Image:
        return self._call_or_fallback(
            "_articulate_cell",
            _fallback_articulate_cell,
            cell_im,
            angle_deg=angle_deg,
            head_dx=head_dx,
            waist_frac=waist_frac,
            neck_frac=neck_frac,
            bottom_excl=bottom_excl,
        )

    def _resize_rgba_clean(self, im_rgba: Image.Image, size: Tuple[int, int]) -> Image.Image:
        return self._call_or_fallback("_resize_rgba_clean", _fallback_resize_rgba_clean, im_rgba, size)

    def has_apply_ai_sheets(self) -> bool:
        return self.mod is not None and hasattr(self.mod, "_apply_ai_sheets_to_atlas")

    def apply_ai_sheets_to_atlas(self, *args: Any, **kwargs: Any) -> Any:
        if self.has_apply_ai_sheets():
            return getattr(self.mod, "_apply_ai_sheets_to_atlas")(*args, **kwargs)
        return None


# ---------------------------------------------------------------------------
# Background Matting, Sprite Sheet Classification & 4-Tier 2x2 Quad Splitting
# ---------------------------------------------------------------------------


def matte_image_auto(
    syn: SynthBridge,
    im: Image.Image,
    orig_path: Optional[Path] = None,
    keep_yellow_butterfly: bool = False,
) -> Image.Image:
    rgba = im.convert("RGBA")
    arr_raw = np.array(rgba, dtype=np.uint8)
    is_trans, _bg, _p90, bg_kind = syn._sample_border_background(arr_raw)
    if is_trans:
        cleaned = syn._strip_grid_divider_bars_arr(arr_raw)
        return syn.filter_isolated_noise(Image.fromarray(cleaned, "RGBA"))
    if bg_kind == "green":
        matted = syn.chroma_matte_green_safe(rgba, keep_yellow_butterfly=keep_yellow_butterfly)
        matted = syn._strip_grid_divider_bars_arr(matted)
        keyed = syn.filter_isolated_noise(Image.fromarray(matted, "RGBA"))
    else:
        keyed = syn.adaptive_remove_background(rgba, orig_path=orig_path, allow_multiple=True)
        arr_k = syn._strip_grid_divider_bars_arr(np.array(keyed, dtype=np.uint8))
        keyed = syn.filter_isolated_noise(Image.fromarray(arr_k, "RGBA"))
    return keyed


def find_clean_valley(mass_1d: np.ndarray, lo: int, hi: int, min_side_area: int = 80) -> Tuple[int, int, bool]:
    n = len(mass_1d)
    lo = max(1, min(n - 2, int(lo)))
    hi = max(lo + 1, min(n - 1, int(hi)))
    cum = np.cumsum(mass_1d)
    total = int(cum[-1])
    if total < min_side_area * 2:
        idx = (lo + hi) // 2
        return idx, int(mass_1d[idx]), False
    valid_idx = [
        i for i in range(lo, hi)
        if int(cum[i - 1]) >= min_side_area and (total - int(cum[i])) >= min_side_area
    ]
    if not valid_idx:
        idx = lo + int(np.argmin(mass_1d[lo:hi]))
        return idx, int(mass_1d[idx]), False
    min_val = min(int(mass_1d[i]) for i in valid_idx)
    best_run: List[int] = []
    cur_run: List[int] = []
    for i in valid_idx:
        if int(mass_1d[i]) <= min_val + 1:
            if not cur_run or i == cur_run[-1] + 1:
                cur_run.append(i)
            else:
                if len(cur_run) > len(best_run):
                    best_run = cur_run
                cur_run = [i]
        else:
            if len(cur_run) > len(best_run):
                best_run = cur_run
            cur_run = []
    if len(cur_run) > len(best_run):
        best_run = cur_run
    mid = best_run[len(best_run) // 2] if best_run else valid_idx[0]
    return mid, int(mass_1d[mid]), True


def _prune_thin_bar_components(sp: Image.Image) -> Image.Image:
    sp_arr = np.array(sp.convert("RGBA"), dtype=np.uint8)
    mask = sp_arr[:, :, 3] > 16
    labeled, num = ndi.label(mask, structure=np.ones((3, 3), dtype=int))
    if num <= 1:
        return sp
    sizes = np.bincount(labeled.ravel())[1:]
    main_area = int(sizes.max()) if len(sizes) > 0 else 0
    if main_area <= 0:
        return sp
    slices = ndi.find_objects(labeled)
    for comp_id, sl in enumerate(slices, start=1):
        if sl is None:
            continue
        area = int(sizes[comp_id - 1])
        if area == main_area:
            continue
        ch = sl[0].stop - sl[0].start
        cw = sl[1].stop - sl[1].start
        min_d = max(1, min(ch, cw))
        max_d = max(ch, cw)
        if min_d <= 26 and max_d >= min_d * 4.5 and area < main_area * 0.35:
            sp_arr[labeled == comp_id] = 0
    return Image.fromarray(sp_arr, "RGBA")


def pad_clean_single(syn: SynthBridge, sp: Image.Image) -> Image.Image:
    cleaned = _prune_thin_bar_components(syn.filter_isolated_noise(sp))
    tight = syn._crop_tight(syn.filter_isolated_noise(cleaned))
    pad = max(16, int(round(max(tight.width, tight.height) * 0.08)))
    canvas = Image.new("RGBA", (tight.width + pad * 2, tight.height + pad * 2), (0, 0, 0, 0))
    canvas.alpha_composite(tight, (pad, pad))
    return canvas


def _split_quad_by_cc(syn: SynthBridge, arr_rgba: np.ndarray) -> List[Image.Image]:
    fg_m = arr_rgba[:, :, 3] > 16
    total_fg = int(fg_m.sum())
    if total_fg < 320:
        return []
    ys_all, xs_all = np.where(fg_m)
    fx0, fx1 = int(xs_all.min()), int(xs_all.max()) + 1
    fy0, fy1 = int(ys_all.min()), int(ys_all.max()) + 1
    fw = max(1, fx1 - fx0)
    fh = max(1, fy1 - fy0)

    def _find_4_seeds(mask_bool: np.ndarray) -> Tuple[Optional[np.ndarray], Optional[np.ndarray], List[int]]:
        lab_i, n_cc = ndi.label(mask_bool, structure=np.ones((3, 3), dtype=int))
        if n_cc < 4:
            return None, None, []
        sz_i = np.bincount(lab_i.ravel())
        sz_i[0] = 0
        min_major = max(80, int(total_fg * 0.02))
        major = [cid for cid in range(1, n_cc + 1) if int(sz_i[cid]) >= min_major]
        major.sort(key=lambda cid: int(sz_i[cid]), reverse=True)
        if len(major) < 4:
            return None, None, []
        top4_i = major[:4]
        if int(sz_i[top4_i[3]]) < max(min_major, int(0.12 * int(sz_i[top4_i[0]]))):
            return None, None, []
        # Reject if there is a massive 5th figure comparable to top4 (e.g. 3x2 / 4x3 sheet)
        if len(major) >= 5 and int(sz_i[major[4]]) >= int(0.55 * int(sz_i[top4_i[3]])):
            return None, None, []
        return lab_i, sz_i, top4_i

    lab, sz, top4 = _find_4_seeds(fg_m)
    used_eroded = False
    if len(top4) < 4:
        eroded = ndi.binary_erosion(fg_m, iterations=3)
        lab_e, sz_e, top4_e = _find_4_seeds(eroded)
        if len(top4_e) == 4:
            lab, sz, top4 = lab_e, sz_e, top4_e
            used_eroded = True

    if len(top4) < 4 or lab is None or sz is None:
        return []

    slices = ndi.find_objects(lab)
    info = []
    for cid in top4:
        sl = slices[cid - 1]
        if sl is None:
            return []
        sub_m = lab[sl] == cid
        ly, lx = np.where(sub_m)
        cx = float(sl[1].start + lx.mean())
        cy = float(sl[0].start + ly.mean())
        info.append({"cid": cid, "cx": cx, "cy": cy, "area": int(sz[cid])})

    info_by_y = sorted(info, key=lambda d: d["cy"])
    top_pair = sorted(info_by_y[:2], key=lambda d: d["cx"])
    bot_pair = sorted(info_by_y[2:], key=lambda d: d["cx"])
    tl_info, tr_info = top_pair[0], top_pair[1]
    bl_info, br_info = bot_pair[0], bot_pair[1]

    if (min(bl_info["cy"], br_info["cy"]) - max(tl_info["cy"], tr_info["cy"])) < 0.14 * fh:
        return []
    if (tr_info["cx"] - tl_info["cx"]) < 0.16 * fw or (br_info["cx"] - bl_info["cx"]) < 0.16 * fw:
        return []

    ordered_cids = [int(tl_info["cid"]), int(tr_info["cid"]), int(bl_info["cid"]), int(br_info["cid"])]
    hh, ww = fg_m.shape
    ds = 2 if max(hh, ww) >= 600 else 1
    seed_masks = [(lab == cid) for cid in ordered_cids]
    dist_stack = np.stack([ndi.distance_transform_edt(~m[::ds, ::ds]) for m in seed_masks], axis=0)
    nearest_ds = np.argmin(dist_stack, axis=0)
    min_dist_ds = np.min(dist_stack, axis=0)
    max_frag_dist = max(40.0, 0.14 * max(hh, ww)) / ds

    if used_eroded:
        ys_fg, xs_fg = np.where(fg_m)
        ny_ds = np.clip(ys_fg // ds, 0, nearest_ds.shape[0] - 1)
        nx_ds = np.clip(xs_fg // ds, 0, nearest_ds.shape[1] - 1)
        owner = nearest_ds[ny_ds, nx_ds]
        ok_d = min_dist_ds[ny_ds, nx_ds] <= max_frag_dist
        cluster_masks = [np.zeros_like(fg_m) for _ in range(4)]
        for k in range(4):
            sel = ok_d & (owner == k)
            cluster_masks[k][ys_fg[sel], xs_fg[sel]] = True
    else:
        cluster_masks = [m.copy() for m in seed_masks]
        seed_set = set(ordered_cids)
        all_slices = ndi.find_objects(lab)
        for cid in range(1, int(lab.max()) + 1):
            if cid in seed_set:
                continue
            sl = all_slices[cid - 1]
            if sl is None:
                continue
            fmask = lab[sl] == cid
            fy_f, fx_f = np.where(fmask)
            if len(fy_f) == 0:
                continue
            ny_f = np.clip((sl[0].start + fy_f) // ds, 0, dist_stack.shape[1] - 1)
            nx_f = np.clip((sl[1].start + fx_f) // ds, 0, dist_stack.shape[2] - 1)
            d_per_seed = [float(dist_stack[k, ny_f, nx_f].min()) for k in range(4)]
            best_k = int(np.argmin(d_per_seed))
            if d_per_seed[best_k] <= max_frag_dist:
                cluster_masks[best_k][sl] |= fmask

    imgs = []
    for k in range(4):
        out_k = np.where(cluster_masks[k][:, :, None], arr_rgba, 0).astype(np.uint8)
        imgs.append(syn._crop_tight(Image.fromarray(out_k, "RGBA")))
    return imgs


def split_stylized_quad_2x2(
    syn: SynthBridge,
    keyed: Image.Image,
    require_strict_quad: bool = False,
) -> Tuple[str, List[Dict[str, Any]]]:
    """
    4-tier robust 2×2 quad splitting into isolated RGBA anchors (TL=front, TR=side, BL=sleep, BR=hold).
    If `require_strict_quad` is True (used during `import-result` classification), only succeeds when a
    genuine 2×2 4-quadrant structure is verified.
    """
    if not syn._has_visible_foreground(keyed, min_pixels=64):
        raise PipelineError("EMPTY_SHEET", "生成的图像中未检测到有效角色像素。")

    arr = np.array(keyed.convert("RGBA"), dtype=np.uint8)
    h, w = arr.shape[:2]
    fg = arr[:, :, 3] > 16

    def split_cell_isolated(cell_img: Image.Image) -> List[Image.Image]:
        pieces = syn._split_combined_views(cell_img)
        valid = [p for p in pieces if p.width >= 20 and p.height >= 20 and syn._has_visible_foreground(p, min_pixels=60)]
        return valid if valid else ([cell_img] if syn._has_visible_foreground(cell_img, min_pixels=60) else [])

    def build_quad_cells(
        tl_raw: Optional[Image.Image],
        tr_raw: Optional[Image.Image],
        bl_raw: Optional[Image.Image],
        br_raw: Optional[Image.Image],
        allow_resplit: bool = True,
    ) -> List[Tuple[Image.Image, str, str]]:
        quad_specs = [
            (tl_raw, "quad_tl"),
            (tr_raw, "quad_tr"),
            (bl_raw, "quad_bl"),
            (br_raw, "quad_br"),
        ]
        extracted: List[Tuple[Image.Image, str, str]] = []
        for raw_q, tag in quad_specs:
            if raw_q is None or not syn._has_visible_foreground(raw_q, min_pixels=80):
                continue
            if allow_resplit and syn._looks_like_multi_figure_collage(raw_q):
                subs = split_cell_isolated(raw_q)
            else:
                subs = [raw_q]
            for sub_sp in subs:
                hint = ""
                akey = ""
                if len(subs) == 1:
                    if tag == "quad_tl":
                        hint = "front"
                        akey = "front"
                    elif tag == "quad_tr":
                        hint = "right_side" if syn.detect_side_faces_right(sub_sp) else "left_side"
                        akey = "side"
                    elif tag == "quad_bl":
                        hint = "action"
                        akey = "sleep"
                    elif tag == "quad_br":
                        hint = "action"
                        akey = "hold"
                extracted.append((sub_sp, hint, akey))
        return extracted

    quad_cells: List[Tuple[Image.Image, str, str]] = []
    split_tier = "none"

    # Tier 1 (Horizontal-first): full-width horizontal valley in 32%..68% -> split_lr on top & bottom bands
    row_mass = fg.sum(axis=1)
    gy, gy_val, gy_both = find_clean_valley(row_mass, int(h * 0.32), int(h * 0.68), min_side_area=80)
    if gy_both and float(gy_val) <= max(10.0, w * 0.05):
        top_band = keyed.crop((0, 0, w, gy))
        bot_band = keyed.crop((0, gy, w, h))

        def split_lr(band_im: Image.Image) -> Tuple[Image.Image, Image.Image, bool]:
            ba = np.array(band_im)[:, :, 3] > 16
            bh_b, bw_b = ba.shape
            col_m = ba.sum(axis=0)
            gx_b, gx_val_b, gx_both_b = find_clean_valley(col_m, int(bw_b * 0.30), int(bw_b * 0.70), min_side_area=80)
            if gx_both_b and float(gx_val_b) <= max(8.0, bh_b * 0.05):
                return band_im.crop((0, 0, gx_b, bh_b)), band_im.crop((gx_b, 0, bw_b, bh_b)), True
            if not require_strict_quad:
                sv = syn._split_combined_views(band_im)
                if len(sv) == 2:
                    return sv[0], sv[1], True
            return band_im.crop((0, 0, gx_b, bh_b)), band_im.crop((gx_b, 0, bw_b, bh_b)), False

        tl_raw, tr_raw, ok_top = split_lr(top_band)
        bl_raw, br_raw, ok_bot = split_lr(bot_band)
        if require_strict_quad:
            cond_ok = ok_top and ok_bot
        else:
            cond_ok = (ok_top or not syn._looks_like_multi_figure_collage(top_band)) and (
                ok_bot or not syn._looks_like_multi_figure_collage(bot_band)
            )
        if cond_ok:
            cand = build_quad_cells(tl_raw, tr_raw, bl_raw, br_raw, allow_resplit=not require_strict_quad)
            min_needed = 3 if require_strict_quad else 2
            if len(cand) >= min_needed:
                quad_cells = cand
                split_tier = "tier1_horizontal_first"

    # Tier 2 (Vertical-first): handles tall BR anchor_hold overlapping top row past y=50%
    if not quad_cells:
        col_mass = fg.sum(axis=0)
        gx, gx_val, gx_both = find_clean_valley(col_mass, int(w * 0.30), int(w * 0.70), min_side_area=80)
        if gx_both and float(gx_val) <= max(10.0, h * 0.05):
            left_col = keyed.crop((0, 0, gx, h))
            right_col = keyed.crop((gx, 0, w, h))

            def split_tb(col_im: Image.Image, ry0_frac: float, ry1_frac: float) -> Tuple[Image.Image, Image.Image, bool]:
                ca = np.array(col_im)[:, :, 3] > 16
                ch_c, cw_c = ca.shape
                row_m = ca.sum(axis=1)
                gy_c, gy_val_c, gy_both_c = find_clean_valley(row_m, int(ch_c * ry0_frac), int(ch_c * ry1_frac), min_side_area=80)
                if gy_both_c and float(gy_val_c) <= max(10.0, cw_c * 0.05):
                    return col_im.crop((0, 0, cw_c, gy_c)), col_im.crop((0, gy_c, cw_c, ch_c)), True
                return col_im.crop((0, 0, cw_c, gy_c)), col_im.crop((0, gy_c, cw_c, ch_c)), False

            tl_raw, bl_raw, ok_l = split_tb(left_col, 0.25, 0.78)
            tr_raw, br_raw, ok_r = split_tb(right_col, 0.20, 0.75)
            if ok_l and ok_r:
                cand = build_quad_cells(tl_raw, tr_raw, bl_raw, br_raw, allow_resplit=not require_strict_quad)
                min_needed = 3 if require_strict_quad else 2
                if len(cand) >= min_needed:
                    quad_cells = cand
                    split_tier = "tier2_vertical_first"

    # Tier 3 (4-Cluster Connected-Component Fallback): handles simultaneous H & V staggered overlap
    if not quad_cells:
        cc_quads = _split_quad_by_cc(syn, arr)
        if len(cc_quads) == 4:
            cand = build_quad_cells(cc_quads[0], cc_quads[1], cc_quads[2], cc_quads[3], allow_resplit=False)
            min_needed = 3 if require_strict_quad else 2
            if len(cand) >= min_needed:
                quad_cells = cand
                split_tier = "tier3_cc_4cluster"

    if require_strict_quad and not quad_cells:
        return "none", []

    if not quad_cells:
        figs = syn._split_combined_views(keyed)
        for idx_f, fig in enumerate(figs):
            if syn._has_visible_foreground(fig, min_pixels=60):
                akey = "front" if idx_f == 0 else ("side" if idx_f == 1 else "")
                quad_cells.append((fig, "front" if idx_f == 0 else "", akey))
        if quad_cells:
            split_tier = "fallback_split_combined"

    # Tier 4 (Hard Single-Subject Guard on front): NEVER return a multi-figure collage as front
    front_idx = next((i for i, (_sp, _h, ak) in enumerate(quad_cells) if ak == "front"), 0 if quad_cells else -1)
    if front_idx >= 0:
        f_sp, f_hint, _f_akey = quad_cells[front_idx]
        if syn._looks_like_multi_figure_collage(f_sp):
            isolated_tl = syn._isolate_top_left_figure(f_sp)
            if syn._has_visible_foreground(isolated_tl, min_pixels=60):
                quad_cells[front_idx] = (isolated_tl, f_hint or "front", "front")
                split_tier = f"{split_tier}+tier4_front_tl_guard"

    results: List[Dict[str, Any]] = []
    for idx, (sp, hint, akey) in enumerate(quad_cells):
        padded = pad_clean_single(syn, sp)
        results.append({
            "image": padded,
            "name": f"stylized_{akey or ('view_' + str(idx + 1))}.png",
            "roleHint": hint,
            "anchorKey": akey,
        })
    return split_tier, results


def detect_sprite_grid_kind(keyed: Image.Image) -> str:
    """
    Distinguish full sprite sheets (`sheet-8x11` or `sheet-4x3`) from 2×2 quads or single figures
    using resolution, aspect ratio, grid cell foreground occupancy, and grid-boundary valley contrast.
    """
    w, h = keyed.size
    arr = np.array(keyed.convert("RGBA"), dtype=np.uint8)
    fg = arr[:, :, 3] > 16
    total_fg = int(fg.sum())
    if total_fg < 400:
        return ""

    def _grid_occupancy(cols: int, rows: int, min_cell_ratio: float = 0.025) -> Tuple[int, int, int, float]:
        cw = w / float(cols)
        ch = h / float(rows)
        occ_cells = 0
        occ_rows = set()
        occ_cols = set()
        for r in range(rows):
            y0, y1 = int(round(r * ch)), int(round((r + 1) * ch))
            for c in range(cols):
                x0, x1 = int(round(c * cw)), int(round((c + 1) * cw))
                sub = fg[y0:y1, x0:x1]
                if sub.size > 0 and int(sub.sum()) >= max(36, int(sub.size * min_cell_ratio)):
                    occ_cells += 1
                    occ_rows.add(r)
                    occ_cols.add(c)
        # Compare foreground density near internal grid lines vs cell centers
        border_hits = 0
        border_total = 0
        for c in range(1, cols):
            gx = int(round(c * cw))
            b_slice = fg[:, max(0, gx - 2):min(w, gx + 2)]
            border_hits += int(b_slice.sum())
            border_total += b_slice.size
        for r in range(1, rows):
            gy = int(round(r * ch))
            b_slice = fg[max(0, gy - 2):min(h, gy + 2), :]
            border_hits += int(b_slice.sum())
            border_total += b_slice.size
        border_density = (border_hits / float(max(1, border_total)))
        overall_density = total_fg / float(max(1, w * h))
        valley_ratio = border_density / max(1e-4, overall_density)
        return occ_cells, len(occ_rows), len(occ_cols), valley_ratio

    # 1. Check 8x11 sprite atlas (canonical 1536x2288, cell ratio ~192/208 = 0.923)
    cell_aspect_8x11 = (w / 8.0) / max(1.0, (h / 11.0))
    if w >= 640 and h >= 880 and abs(cell_aspect_8x11 - (192.0 / 208.0)) <= 0.16:
        occ_cells, occ_r, occ_c, v_ratio = _grid_occupancy(8, 11, min_cell_ratio=0.025)
        if occ_cells >= 18 and occ_r >= 6 and occ_c >= 4 and v_ratio <= 0.65:
            return "sheet-8x11"

    # 2. Check 4x3 sprite sheet (4 cols x 3 rows = 12 cells)
    cell_aspect_4x3 = (w / 4.0) / max(1.0, (h / 3.0))
    if w >= 320 and h >= 240 and 0.72 <= cell_aspect_4x3 <= 1.32:
        occ_cells, occ_r, occ_c, v_ratio = _grid_occupancy(4, 3, min_cell_ratio=0.03)
        if occ_cells >= 7 and occ_r == 3 and occ_c >= 3 and v_ratio <= 0.55:
            return "sheet-4x3"

    return ""


# ---------------------------------------------------------------------------
# Style Reference & Subject Grid Rendering (`1-画风参考.png` & `2-我家猫咪参考.png`)
# ---------------------------------------------------------------------------


def _render_builtin_dahei_style_anchor(size: int = 512) -> Image.Image:
    """Render a clean built-in 2D cartoon black cat ('大黑 dahei') style reference on pure white #FFFFFF."""
    im = Image.new("RGBA", (size, size), (255, 255, 255, 255))
    draw = ImageDraw.Draw(im)
    outline = (24, 26, 24, 255)
    body_fill = (38, 41, 39, 255)
    shade_fill = (28, 30, 29, 255)
    ear_inner = (218, 152, 148, 255)
    eye_sclera = (242, 214, 108, 255)
    eye_olive = (134, 168, 88, 255)
    pupil = (20, 22, 20, 255)
    hi = (255, 255, 255, 255)

    # Curled right tail
    draw.rounded_rectangle([296, 368, 412, 416], radius=24, fill=body_fill, outline=outline, width=6)
    # Seated body
    draw.ellipse([166, 246, 346, 434], fill=body_fill, outline=outline, width=6)
    draw.ellipse([198, 286, 314, 424], fill=shade_fill)
    # Planted front paws
    draw.rounded_rectangle([196, 384, 248, 438], radius=22, fill=body_fill, outline=outline, width=6)
    draw.rounded_rectangle([264, 384, 316, 438], radius=22, fill=body_fill, outline=outline, width=6)
    # Ears
    draw.polygon([(156, 174), (172, 78), (236, 132)], fill=body_fill, outline=outline)
    draw.polygon([(356, 174), (340, 78), (276, 132)], fill=body_fill, outline=outline)
    draw.polygon([(172, 158), (182, 100), (222, 136)], fill=ear_inner)
    draw.polygon([(340, 158), (330, 100), (290, 136)], fill=ear_inner)
    # Chibi head
    draw.ellipse([142, 118, 370, 302], fill=body_fill, outline=outline, width=6)
    # Expressive eyes
    for ex in (182, 278):
        draw.ellipse([ex, 184, ex + 52, 236], fill=eye_sclera, outline=outline, width=4)
        draw.ellipse([ex + 6, 190, ex + 46, 230], fill=eye_olive)
        draw.ellipse([ex + 16, 198, ex + 36, 222], fill=pupil)
        draw.ellipse([ex + 12, 194, ex + 22, 204], fill=hi)
    # Nose & mouth
    draw.polygon([(250, 238), (262, 238), (256, 246)], fill=ear_inner)
    draw.arc([238, 242, 256, 258], start=10, end=170, fill=hi, width=3)
    draw.arc([256, 242, 274, 258], start=10, end=170, fill=hi, width=3)
    return im.convert("RGB")


def _locate_style_source(config: Dict[str, Any]) -> Tuple[Optional[Image.Image], str, Optional[Path]]:
    """
    Resolve style reference input from `config`.
    Returns `(pil_image_or_None, style_type, atlas_path_if_8x11)`.
    """
    style_ref = cfg_get(config, "styleRef", "style_ref", default={})
    if isinstance(style_ref, str):
        style_ref = {"type": "variant", "path": style_ref}
    elif not isinstance(style_ref, dict):
        style_ref = {}

    style_type = str(style_ref.get("type") or "template").strip().lower()
    if style_type in ("none", "text-only"):
        return None, "none", None
    data_url = str(style_ref.get("dataUrl") or style_ref.get("data_url") or cfg_get(config, "styleDataUrl", "style_data_url", default="") or "").strip()
    if data_url:
        raw_bytes, _ = decode_data_url_or_b64(data_url)
        with Image.open(io.BytesIO(raw_bytes)) as im:
            im.load()
            return im.copy(), style_type or "custom", None

    direct_candidates = [
        style_ref.get("atlasPath"),
        style_ref.get("atlas_path"),
        style_ref.get("path"),
        style_ref.get("thumbPath"),
        style_ref.get("thumb_path"),
        cfg_get(config, "style_atlas_path", "styleAtlasPath"),
        cfg_get(config, "style_ref_path", "styleRefPath", "style_path", "stylePath"),
        cfg_get(config, "atlas_path", "atlasPath"),
        cfg_get(config, "thumb_path", "thumbPath"),
    ]
    for p_raw in direct_candidates:
        if p_raw and os.path.isfile(str(p_raw)):
            p = Path(str(p_raw)).resolve()
            with Image.open(p) as im:
                im.load()
                cp = im.copy()
            is_8x11 = cp.width >= 1024 and cp.height >= 1400 and abs((cp.width / 8.0) / (cp.height / 11.0) - (192.0 / 208.0)) < 0.14
            return cp, style_type, (p if is_8x11 else None)

    # Check common local MeowPet template locations for built-in default template `dahei`
    pack_id = str(style_ref.get("packId") or DEFAULT_TEMPLATE_ID).strip() or DEFAULT_TEMPLATE_ID
    variant_id = str(style_ref.get("variantId") or DEFAULT_TEMPLATE_ID).strip() or DEFAULT_TEMPLATE_ID
    here = Path(__file__).resolve().parent
    home = Path.home()
    search_paths = [
        here.parent / "assets" / pack_id / f"{variant_id}.png",
        here.parent / "assets" / f"{variant_id}.png",
        here.parent / "Resources" / f"{variant_id}.png",
        home / ".meow-pet" / "packs" / pack_id / f"{variant_id}.png",
        home / ".meow-pet" / "templates" / f"{variant_id}.png",
    ]
    for sp in search_paths:
        if sp.is_file():
            with Image.open(sp) as im:
                im.load()
                cp = im.copy()
            is_8x11 = cp.width >= 1024 and cp.height >= 1400 and abs((cp.width / 8.0) / (cp.height / 11.0) - (192.0 / 208.0)) < 0.14
            return cp, style_type, (sp.resolve() if is_8x11 else None)

    return None, style_type, None


def export_style_reference_png(
    syn: SynthBridge,
    src_im: Optional[Image.Image],
    style_type: str,
    out_png: Path,
) -> Path:
    """
    Export clean high-res white-background style reference (`1-画风参考.png` or `1-猫咪基准图.png`).
    - If `src_im` is an 8×11 or 4×3 sprite sheet, accurately crop `R00C0` and upscale cleanly onto `#FFFFFF`.
    - If `src_im` is a custom single reference image, normalize onto `#FFFFFF` cleanly without cropping off 11/12ths.
    - If `src_im` is None, emit built-in clean `大黑 (dahei)` 2D cartoon anchor.
    """
    if src_im is None:
        anchor = _render_builtin_dahei_style_anchor(512)
        atomic_save_image(anchor, out_png, fmt="PNG")
        return out_png

    try:
        src_im = ImageOps.exif_transpose(src_im)
    except Exception:
        pass
    rgba = src_im.convert("RGBA")
    w, h = rgba.size

    keyed_probe = matte_image_auto(syn, rgba)
    sheet_kind = detect_sprite_grid_kind(keyed_probe)

    is_8x11_geom = (w >= 768 and h >= 600 and (
        (w % 192 == 0 and h % 208 == 0)
        or abs((w / 8.0) / max(1.0, h / 11.0) - (192.0 / 208.0)) < 0.12
    ))
    is_4x3_geom = (
        style_type != "custom"
        and w >= 512
        and h >= 384
        and w % 4 == 0
        and h % 3 == 0
        and 0.80 <= ((w / 4.0) / max(1.0, h / 3.0)) <= 1.25
    )

    if sheet_kind == "sheet-8x11" or (style_type != "custom" and is_8x11_geom):
        cw = 192 if (w == 1536 and h == 2288) else (w // 8)
        ch = 208 if (w == 1536 and h == 2288) else (h // 11)
        cell = rgba.crop((0, 0, cw, ch))
        cell = matte_image_auto(syn, cell)
        if syn._has_visible_foreground(cell, min_pixels=24):
            cell = syn._crop_tight(cell)
        tw, th = 512, 512
        bg = Image.new("RGBA", (tw, th), (255, 255, 255, 255))
        pad = 36
        sc = min((tw - pad * 2) / float(max(1, cell.width)), (th - pad * 2) / float(max(1, cell.height)))
        nw, nh = max(1, int(round(cell.width * sc))), max(1, int(round(cell.height * sc)))
        resized = syn._resize_rgba_clean(cell, (nw, nh))
        bg.alpha_composite(resized, ((tw - nw) // 2, (th - nh) // 2))
        atomic_save_image(bg.convert("RGB"), out_png, fmt="PNG")
        return out_png

    if sheet_kind == "sheet-4x3" or is_4x3_geom:
        cw, ch = w // 4, h // 3
        cell = rgba.crop((0, 0, cw, ch))
        cell = matte_image_auto(syn, cell)
        if syn._has_visible_foreground(cell, min_pixels=24):
            cell = syn._crop_tight(cell)
        tw, th = 512, 512
        bg = Image.new("RGBA", (tw, th), (255, 255, 255, 255))
        pad = 36
        sc = min((tw - pad * 2) / float(max(1, cell.width)), (th - pad * 2) / float(max(1, cell.height)))
        nw, nh = max(1, int(round(cell.width * sc))), max(1, int(round(cell.height * sc)))
        resized = syn._resize_rgba_clean(cell, (nw, nh))
        bg.alpha_composite(resized, ((tw - nw) // 2, (th - nh) // 2))
        atomic_save_image(bg.convert("RGB"), out_png, fmt="PNG")
        return out_png

    # Custom or single-character style reference: normalize cleanly onto white canvas
    arr_raw = np.array(rgba, dtype=np.uint8)
    is_trans, _bg, _p90, bg_kind = syn._sample_border_background(arr_raw)
    if is_trans or bg_kind == "green":
        clean_fg = matte_image_auto(syn, rgba)
        if syn._has_visible_foreground(clean_fg, min_pixels=32):
            rgba = syn._crop_tight(clean_fg)

    max_side = 640
    pad = 24
    sc = min((max_side - pad * 2) / float(max(1, rgba.width)), (max_side - pad * 2) / float(max(1, rgba.height)))
    nw = max(1, int(round(rgba.width * sc)))
    nh = max(1, int(round(rgba.height * sc)))
    tw = max(384, nw + pad * 2)
    th = max(384, nh + pad * 2)
    bg = Image.new("RGBA", (tw, th), (255, 255, 255, 255))
    resized = syn._resize_rgba_clean(rgba, (nw, nh))
    bg.alpha_composite(resized, ((tw - nw) // 2, (th - nh) // 2))
    atomic_save_image(bg.convert("RGB"), out_png, fmt="PNG")
    return out_png


def _load_cjk_font(size: int) -> Tuple[Any, bool]:
    candidates = [
        "/System/Library/Fonts/Hiragino Sans GB.ttc",
        "/System/Library/Fonts/STHeiti Medium.ttc",
        "/System/Library/Fonts/PingFang.ttc",
        "/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
        "/Library/Fonts/Arial Unicode.ttf",
        "C:/Windows/Fonts/msyh.ttc",
        "C:/Windows/Fonts/simhei.ttf",
        "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
        "/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
    ]
    for fp in candidates:
        if os.path.exists(fp):
            try:
                return ImageFont.truetype(fp, size), True
            except Exception:
                continue
    for latin_fp in ("/System/Library/Fonts/Helvetica.ttc", "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"):
        if os.path.exists(latin_fp):
            try:
                return ImageFont.truetype(latin_fp, size), False
            except Exception:
                continue
    return ImageFont.load_default(), False


def _load_subject_inputs(config: Dict[str, Any]) -> List[Dict[str, Any]]:
    raw_list = cfg_get(config, "files", "subject_files", "subjectFiles", default=[])
    if not isinstance(raw_list, list) or len(raw_list) == 0:
        raise PipelineError("MISSING_INPUT", "请先提供至少 1 张猫咪参考照片（最多 16 张）。")

    loaded: List[Dict[str, Any]] = []
    for idx, item in enumerate(raw_list[:16]):
        if isinstance(item, str):
            item = {"path": item}
        if not isinstance(item, dict):
            continue
        name = str(item.get("name") or f"photo_{idx + 1}.png")
        role_hint = str(cfg_get(item, "roleHint", "role_hint", default="") or "").strip().lower()
        p_str = str(item.get("path") or "").strip()
        d_url = str(cfg_get(item, "dataUrl", "data_url", "base64", default="") or "").strip()

        if p_str and os.path.isfile(p_str):
            with Image.open(p_str) as im:
                im.load()
                pil_im = im.copy()
        elif d_url:
            raw_bytes, _ = decode_data_url_or_b64(d_url)
            with Image.open(io.BytesIO(raw_bytes)) as im:
                im.load()
                pil_im = im.copy()
        else:
            raise PipelineError("INVALID_SUBJECT_FILE", f"无法读取第 {idx + 1} 张猫咪照片（{name}）。")

        loaded.append({"image": pil_im, "name": name, "roleHint": role_hint})

    if not loaded:
        raise PipelineError("MISSING_INPUT", "未找到有效的猫咪照片输入。")
    return loaded


def build_subject_reference_sheet(subject_items: Sequence[Dict[str, Any]], out_png: Path) -> Path:
    """Merge 1..16 user cat photos with angle labels into a crisp reference grid (`2-我家猫咪参考.png`)."""
    items = list(subject_items)[:16]
    n = len(items)
    if n == 0:
        raise PipelineError("MISSING_INPUT", "猫咪照片列表为空。")

    if n == 1:
        cols, rows, card_w, card_h = 1, 1, 720, 720
    elif n == 2:
        cols, rows, card_w, card_h = 2, 1, 560, 560
    elif n <= 4:
        cols, rows, card_w, card_h = 2, 2, 520, 520
    elif n <= 6:
        cols, rows, card_w, card_h = 3, 2, 440, 440
    elif n <= 9:
        cols, rows, card_w, card_h = 3, 3, 400, 400
    elif n <= 12:
        cols, rows, card_w, card_h = 4, 3, 360, 360
    else:
        cols, rows, card_w, card_h = 4, 4, 340, 340

    margin = 24
    gap = 18
    header_h = 44
    canvas_w = margin * 2 + cols * card_w + (cols - 1) * gap
    canvas_h = margin * 2 + rows * card_h + (rows - 1) * gap

    sheet = Image.new("RGB", (canvas_w, canvas_h), (244, 245, 247))
    draw = ImageDraw.Draw(sheet)
    font, has_cjk = _load_cjk_font(20 if card_w >= 440 else 17)

    for idx, it in enumerate(items):
        r = idx // cols
        c = idx % cols
        x0 = margin + c * (card_w + gap)
        y0 = margin + r * (card_h + gap)
        x1 = x0 + card_w
        y1 = y0 + card_h

        draw.rounded_rectangle([x0, y0, x1, y1], radius=14, fill=(255, 255, 255), outline=(210, 214, 222), width=2)
        draw.rounded_rectangle([x0 + 6, y0 + 6, x1 - 6, y0 + header_h], radius=10, fill=(235, 239, 245))

        role = str(it.get("roleHint") or "").strip().lower()
        if has_cjk:
            lbl = f"#{idx + 1} {ROLE_TEXT_MAP.get(role, '参考图')}"
        else:
            lbl = f"#{idx + 1} {ROLE_ASCII_MAP.get(role, 'REF')}"
        draw.text((x0 + 16, y0 + 12), lbl, fill=(17, 24, 39), font=font)

        raw_im: Image.Image = it["image"]
        try:
            oriented = ImageOps.exif_transpose(raw_im)
        except Exception:
            oriented = raw_im
        rgba = oriented.convert("RGBA")
        card_bg = Image.new("RGBA", rgba.size, (255, 255, 255, 255))
        comp = Image.alpha_composite(card_bg, rgba).convert("RGB")

        pad_x, pad_y = 14, 12
        avail_w = card_w - pad_x * 2
        avail_h = card_h - header_h - pad_y * 2
        scale = min(avail_w / float(max(1, comp.width)), avail_h / float(max(1, comp.height)))
        nw = max(1, int(round(comp.width * scale)))
        nh = max(1, int(round(comp.height * scale)))
        resized = comp.resize((nw, nh), Image.Resampling.LANCZOS)
        px = x0 + pad_x + (avail_w - nw) // 2
        py = y0 + header_h + pad_y + (avail_h - nh) // 2
        sheet.paste(resized, (px, py))

    atomic_save_image(sheet, out_png, fmt="PNG")
    return out_png


# ---------------------------------------------------------------------------
# Prompt Builders (Chinese Client Prompts & Precision English Stage A/B Prompts)
# ---------------------------------------------------------------------------


PHOTO_DETAIL_AUDIT_ZH = (
    "【特征核对铁律】下笔前须逐项比对猫咪照片，有该特征则精准还原、无则保持原色，严禁偷懒画成对称通用猫："
    "1.破除对称：如实还原左右脸、双耳及躯干的不对称花纹与脸斑，禁止镜像复制；"
    "2.面部微距：保留额头、鼻梁、嘴角、下巴的小斑点及鼻头真实拼色，勿擅自抹平；"
    "3.四爪独立：逐只核对四爪的白手套或色斑高度，禁止画成同一高度；"
    "4.首尾特征：锁定真实瞳色、耳尖与耳内色、胸口白毛范围，以及尾巴环纹与尾尖色；"
    "5.四格锁定：2×2 四格不同姿势间，所有花纹的左右归属、比例与位置须全程一致，严禁斑点漂移或换边。"
)

PHOTO_DETAIL_AUDIT_EN = (
    "[MANDATORY PHOTO AUDIT] Inspect the reference cat photo item by item before drawing. "
    "Reproduce markings only where actually present (keep solid fur clean); NEVER default to a generic symmetrical cat: "
    "1. Break Symmetry: Map exact left-versus-right differences in face patches, ears, and body markings; never mirror patterns. "
    "2. Facial Micro-Details: Preserve tiny spots on forehead, nose bridge, mouth corners, and chin, plus exact nose color (including two-tone or speckled noses). "
    "3. Four Distinct Paws: Check each leg individually for exact white-sock height or dark blotches; never make all four paws identical. "
    "4. Head-to-Tail Anchors: Lock true eye color, ear-tip and inner-ear tones, chest white-fur boundary, tail ring stripes, and tail-tip color. "
    "5. Cross-Frame Lock: Across all poses in the sheet, keep every marking locked to its exact anatomical side, scale, and placement; no pattern drift, missing spots, or left-right flipping."
)


def build_chinese_cartoon_bundle_prompt(
    client_id: str,
    cat_name: str,
    trait: str = "",
    asymmetric: bool = False,
    has_style_image: bool = True,
    style_text: str = "",
) -> str:
    norm_client = (client_id or "workbuddy").strip().lower()
    display_cat = (cat_name or "我家猫咪").strip() or "我家猫咪"
    trait_clean = (trait or "").strip()
    style_clean = (style_text or "").strip()

    if has_style_image:
        style_extra = f"同时重点融入「{style_clean}」的艺术画风与质感表现，" if style_clean else ""
        lines = [
            f"请结合我上传的 2 张参考图，为猫咪「{display_cat}」绘制 1 张 `1:1` 正方形的 `2×2` 四宫格 2D 卡通角色设定图：",
            "",
            "【参考图分工】",
            f"1. 图1（`1-画风参考.png`）：仅作 **画风与造型基准**——{style_extra}严格对齐它的线条质感、色彩明暗层次、可爱头身比与五官表现，**绝不要照抄图1的毛色与花纹**。",
            f"2. 图2（`2-我家猫咪参考.png`）：**猫咪「{display_cat}」真实外观参考**——100% 忠实还原图2猫咪的毛色分布、花纹斑块、脸型耳朵、瞳孔颜色、鼻头、爪子与尾巴特征。",
        ]
    else:
        target_style = style_clean or "清新可爱的 2D 手绘卡通插画风"
        lines = [
            f"请参考我上传的猫咪照片（`1-我家猫咪参考.png`），以 **「{target_style}」** 的艺术画风，为猫咪「{display_cat}」绘制 1 张 `1:1` 正方形的 `2×2` 四宫格角色设定图：",
            "",
            "【画风与外观要求】",
            f"1. 目标画风（最高优先级）：严格按照 **「{target_style}」** 的笔触、材质、线条和配色氛围来重绘，整张 4 格画风高度统一，不要生硬保留真实照片质感。",
            f"2. 猫咪外观还原：100% 忠实还原图中猫咪「{display_cat}」的毛色分布、花纹斑块、脸型耳朵、瞳孔颜色、鼻头、爪子与尾巴特征。",
        ]
    if trait_clean:
        lines.append(f"   - 用户重点交代的细节（最高优先级，绝不可漏）：{trait_clean}。")
    if asymmetric:
        lines.append("   - 不对称花纹锁定：请严格保留该猫咪左右两侧真实的非对称毛色斑块与面部花纹，切勿简单镜像对称。")
    lines.append("")
    lines.append(PHOTO_DETAIL_AUDIT_ZH)

    lines.extend([
        "",
        "【2×2 四宫格姿态与排版硬性要求】",
        "- 画幅与底色：`1:1` 正方形画布，全图采用 **100% 纯净单一的纯绿幕底（`#00FF00`）或纯白底（`#FFFFFF`）**（若猫咪眼睛含绿色调，请画成温润橄榄绿/鼠尾草绿，避开刺眼荧光绿 `#00FF00`）。",
        "- 画面干净度：**零网格分割线、零边框方框、零文字标签序号、零地面阴影、零贴纸白边描边**。",
        "- 四格姿态（严格限制在各自象限内，中间横纵留出 `>=12%` 干净空白间距互不触碰）：",
        "  1. **左上格（正面坐立）**：面向正前方端正乖巧坐立，两只前爪并拢稳踩地面，尾巴自然低卷在画面右侧，双眼明亮有神。",
        "  2. **右上格（右侧奔跑）**：面朝画面右方（`+X`）轻快奔跑的完整全身侧视图，头、身体、迈步四肢与尾巴完整清晰。",
        "  3. **左下格（蜷缩趴睡）**：低伏在地面团成紧凑横向椭圆形安静趴睡，双眼轻闭、爪子收拢（不要端坐，不要画背影）。",
        "  4. **右下格（竖直拎起垂挂）**：像被无形提起后颈皮一样呈**细长竖直条状悬空自然垂挂**，头部朝前在上方，窄长躯干、前爪与后腿笔直自然下垂（**严禁画出人手、手指、手臂、项圈或绳子**，完全无手无绳垂挂，并整体缩放在右下格 `y > 54%` 内不越界到上排）。",
    ])

    if norm_client in SKILL_CAPABLE_CLIENTS:
        client_label = CLIENT_DISPLAY_NAMES.get(norm_client, norm_client)
        lines.extend([
            "",
            f"（提示：若当前 {client_label} 已安装喵宠技能，请在生成图片后直接调用喵宠技能自动完成抠图入库并送上桌面；若未安装技能，直接输出并保存该高清 PNG 图片即可。）",
        ])
    else:
        lines.extend([
            "",
            "请直接输出这张高清 1:1 四宫格卡通图，无需添加任何多余文字水印。",
        ])
    return "\n".join(lines)


def build_chinese_row_redraw_prompt(
    row_spec: Dict[str, Any],
    client_id: str = "workbuddy",
    instruction: str = "",
    asymmetric: bool = False,
    has_ref_image: bool = False,
) -> str:
    norm_client = (client_id or "workbuddy").strip().lower()
    code = row_spec["code"]
    lines = [
        f"请参考上传的猫咪基准图，为该 2D 卡通桌宠重绘【{code} · {row_spec['title_zh']}】动作序列图（共 {row_spec['count']} 帧）：",
        "",
        "【角色一致性锁定】",
        "- 图1（`1-猫咪基准图.png`）：必须 100% 保持与图1完全一致的 2D 卡通画风、线条粗细、毛色花纹、瞳色、头身比例与五官细节。",
    ]
    if has_ref_image:
        lines.append("- 图2（`2-补充参考.png`）：补充姿态/细节参考图，请结合其中的姿态或道具细节，但角色外观与画风严格以图1为准。")
    if instruction.strip():
        lines.append(f"- 【最高优先级微调要求】：{instruction.strip()}")
    if asymmetric:
        lines.append("- 【不对称花纹锁定】：严格保留角色真实的左右不对称毛色花纹，切勿镜像翻转。")

    lines.extend([
        "",
        f"【{code} 动作与排版规格】",
        f"- 帧数与网格：**{row_spec['layout_zh']}**（有效动作帧共 **{row_spec['count']} 帧**）。",
        f"- 动作分解：{row_spec['desc_zh']}。",
        "- 纯净背景：全图采用 **100% 纯平涂绿幕底 `#00FF00` 或纯白底 `#FFFFFF`**（若有绿眼请用温润橄榄绿，避开 `#00FF00` 荧光绿）。",
        "- 零杂物红线：**严禁画网格分割线、外框、序号文字、地面投影或贴纸白边**；各帧之间留出充足空白间距互不粘连，各帧角色体型大小严格统一。",
    ])
    if norm_client in SKILL_CAPABLE_CLIENTS:
        lines.append("")
        lines.append(f"（若当前客户端已安装喵宠技能，生成后可直接调用喵宠技能将该行动作图写回 `{code}`；否则请直接保存生成的高清图片。）")
    return "\n".join(lines)


def build_agy_single_call_prompt(
    role_title: str,
    image_paths: Sequence[str],
    image_name: str,
    image_descriptions: Sequence[str],
    layout_instruction: str,
    frame_instructions: Sequence[str],
    extra_note: str = "",
) -> str:
    paths_list = list(image_paths)
    inspected = " and ".join(f"`{p}`" for p in paths_list)
    lines = [
        f"You are generating ONE {role_title} for a 2D desktop-pet character.",
        "Do NOT call `schedule`, `manage_task`, `run_command`, `sips`, Figma MCP tools, or any HTML tools.",
        "",
        "CRITICAL TOOL & SPEED CONSTRAINTS:",
        "- If the built-in `generate_image` tool is directly available in your toolset, call it ONCE; otherwise call `invoke_subagent` on `image-generator` ONCE (NEVER Figma MCP).",
        f'- Pass ONLY {len(paths_list)} image path(s) in `ImagePaths`: {json.dumps(paths_list, ensure_ascii=False)} (NEVER > 2) and `ImageName`: "{image_name}".',
        "- Make STRICTLY ONE generation call (accept the first result immediately, NO v2/v3 retries or self-critique loops) and do NOT call `read_file` on the generated output.",
        "- NEVER call `schedule`, NEVER call `manage_task`, NEVER call `run_command`/`sips`.",
        "",
        "Steps:",
        f"1. Inspect {inspected} with `read_file`:",
        *[f"   {d}" for d in image_descriptions],
        f"2. Generate ONE {layout_instruction}:",
        COMMON_SHEET_RULES_EN,
        *[f"   {fi}" for fi in frame_instructions],
    ]
    if extra_note.strip():
        lines.append(f"   - User Priority Detail: {extra_note.strip()}")
    lines.append(
        "3. If waiting for `image-generator`, end your turn immediately with no `schedule` timer. "
        "Once you have the generated image path, reply immediately ONLY with that exact absolute file path."
    )
    return "\n".join(lines)


def build_api_multimodal_stage_a_prompt(
    cat_name: str,
    trait: str = "",
    custom_prompt: str = "",
    asymmetric: bool = False,
    has_style_image: bool = True,
    style_text: str = "",
) -> str:
    if custom_prompt.strip():
        return custom_prompt.strip()
    style_clean = (style_text or "").strip()
    if has_style_image:
        style_desc = f" Blend with the requested style direction: '{style_clean}'." if style_clean else ""
        lines = [
            "Generate ONE 1:1 square 2×2 four-quadrant stylized desktop-pet character turnaround sheet on a 100% pure flat solid #00FF00 chroma-key green background.",
            f"- Image #1 is ONLY the art style benchmark (match its lineart weight, shading texture, chibi head-to-body ratio, and facial style — NEVER copy Image #1's coat colors or markings!).{style_desc}",
            f"- Image #2 shows the real cat '{cat_name or 'pet'}' — faithfully reproduce 100% of this cat's exact fur colors, markings/patches, ear shape, eye color, nose, paws, and tail.",
        ]
    else:
        target_style = style_clean or "cute 2D hand-illustrated cartoon style"
        lines = [
            f"Generate ONE 1:1 square 2×2 four-quadrant stylized desktop-pet character turnaround sheet in the exact artistic style of: '{target_style}', on a 100% pure flat solid #00FF00 chroma-key green background.",
            f"- Image #1 shows the real cat '{cat_name or 'pet'}' — redraw it strictly into the '{target_style}' art style (NO raw photo cutout!) while faithfully reproducing 100% of this cat's exact fur colors, markings/patches, ear shape, eye color, nose, paws, and tail.",
        ]
    if trait.strip():
        lines.append(f"- User Priority Visual Details (MUST NOT MISS): {trait.strip()}.")
    if asymmetric:
        lines.append("- Preserve exact left/right asymmetric coat and facial markings without mirroring.")
    lines.append(PHOTO_DETAIL_AUDIT_EN)
    lines.extend([
        COMMON_SHEET_RULES_EN,
        "- Top-Left quadrant (FRONT SEATED): Front-facing upright seated cat looking straight ahead, BOTH front paws neatly planted together on ground, tail curled calmly low on viewer-RIGHT, expressive open eyes.",
        "- Top-Right quadrant (SIDE RUNNING PROFILE): Right-facing (+X) energetic full-body side profile trotting/running stride.",
        "- Bottom-Left quadrant (COZY CURLED SLEEP): Cat curled up compactly sleeping low on the ground (wide low oval silhouette, eyes gently closed, NOT sitting upright, NOT back view).",
        "- Bottom-Right quadrant (SLIM VERTICAL SCRUFF-HOLD): Cat floating in an ultra-slim narrow elongated vertical dangling strip as if invisibly lifted by the neck scruff (head facing forward at top, narrow vertical torso, front and hind legs hanging straight down limply; ABSOLUTELY NO human hand, NO fingers, NO arm, NO collar, NO leash — invisible lift only!).",
        "- Strict Quadrant Spatial Budget: Keep Top row y < 46%, Bottom row y > 54%, Left col x < 46%, Right col x > 54% with >= 12% clean empty #00FF00 cross-gutters between all 4 quadrants.",
    ])
    return "\n".join(lines)


# ---------------------------------------------------------------------------
# Local `agy` CLI Runner & Path Extraction
# ---------------------------------------------------------------------------

_AGY_SUPPORTS_EFFORT_CACHE: Dict[str, bool] = {}


def resolve_agy_binary(explicit_bin: str = "") -> str:
    candidates: List[str] = []
    if explicit_bin:
        candidates.append(explicit_bin)
    if os.environ.get("AGY_BIN"):
        candidates.append(os.environ["AGY_BIN"])
    home = Path.home()
    if sys.platform == "win32":
        candidates.extend([
            str(home / ".local" / "bin" / "agy.exe"),
            shutil.which("agy.exe") or "",
            shutil.which("agy") or "",
        ])
    else:
        candidates.extend([
            str(home / ".local" / "bin" / "agy"),
            "/opt/homebrew/bin/agy",
            "/usr/local/bin/agy",
            shutil.which("agy") or "",
        ])

    seen = set()
    for bin_p in candidates:
        if not bin_p or bin_p in seen:
            continue
        seen.add(bin_p)
        if ("/" in bin_p or "\\" in bin_p) and not os.path.isfile(bin_p):
            continue
        try:
            res = subprocess.run([bin_p, "--version"], capture_output=True, text=True, timeout=3)
            if res.returncode == 0:
                return bin_p
        except Exception:
            continue
    return ""


def _agy_supports_effort(agy_bin: str) -> bool:
    if agy_bin in _AGY_SUPPORTS_EFFORT_CACHE:
        return _AGY_SUPPORTS_EFFORT_CACHE[agy_bin]
    ok = False
    try:
        res = subprocess.run([agy_bin, "--help"], capture_output=True, text=True, timeout=3)
        combined = f"{res.stdout}\n{res.stderr}"
        ok = "--effort" in combined
    except Exception:
        ok = False
    _AGY_SUPPORTS_EFFORT_CACHE[agy_bin] = ok
    return ok


def parse_agy_failure_message(code: Optional[int], stdout: str = "", stderr: str = "") -> Optional[PipelineError]:
    combined = f"{stdout}\n{stderr}".lower()
    stripped_stdout = re.sub(r'"imagepaths"\s*:\s*\[[^\]]*\]', "", stdout or "", flags=re.IGNORECASE)
    err_only = f"{stderr}\n{stripped_stdout}".lower()

    if re.search(
        r"(?:\bmaxitems\b|\binvalid[_\s]+arguments?\b|\bimagepaths\b[^.\n]{0,60}\b(?:exceed|exceeds|exceeded|max|maximum|limit|invalid|too many|must have|more than)\b)",
        err_only,
    ):
        return PipelineError("MODEL_INVALID_ARGS", "发送给模型的参考图参数超出限制，请减少参考图数量或改用外部工具导入。")
    if re.search(
        r"(?:\bquota\b|\brate[\s_-]?limit|\btoo many requests\b|\bresource[_\s]exhausted\b|\bhttp\s*429\b|\bstatus\s*429\b|\boverloaded\b)",
        err_only,
    ):
        return PipelineError("MODEL_QUOTA", "模型调用额度暂满或请求过于频繁，请稍后再试。")
    if re.search(
        r"(?:\bunauthorized\b|\bunauthenticated\b|\bnot logged in\b|\bauth\w*\s+expired\b|\bhttp\s*401\b|\bstatus\s*401\b|\bhttp\s*403\b|\bforbidden\b)",
        err_only,
    ):
        return PipelineError("MODEL_AUTH", "本机 Antigravity 尚未登录或授权已过期，请先完成登录后重试。")
    if re.search(r"(?:\btimed out\b|\betimedout\b|\bdeadline exceeded\b)", combined):
        return PipelineError("TIMEOUT", "模型绘制超时，请稍后再试。")
    if code is not None and code != 0:
        return PipelineError("MODEL_EMPTY", "模型未能返回有效图像，请稍后再试或使用外部工具导入。")
    return None


def parse_stream_json_summary(stdout: str = "") -> Tuple[str, str]:
    conversation_id = ""
    deltas: List[str] = []
    result_texts: List[str] = []

    for raw_line in (stdout or "").splitlines():
        line = raw_line.strip()
        if not line or not line.startswith("{"):
            continue
        try:
            obj = json.loads(line)
        except Exception:
            continue
        if not isinstance(obj, dict):
            continue
        if not conversation_id:
            conversation_id = str(obj.get("conversation_id") or obj.get("conversationId") or "").strip()
        ev = obj.get("event")
        if ev == "step_update" and isinstance(obj.get("step_update"), dict):
            su = obj["step_update"]
            if not conversation_id:
                conversation_id = str(su.get("conversation_id") or su.get("conversationId") or "").strip()
            td = su.get("text_delta")
            if isinstance(td, str):
                deltas.append(td)
        elif ev == "result" and isinstance(obj.get("result"), dict):
            ro = obj["result"]
            if not conversation_id:
                conversation_id = str(ro.get("conversation_id") or ro.get("conversationId") or "").strip()
            resp = ro.get("response")
            if isinstance(resp, str):
                result_texts.append(resp)

    if not conversation_id:
        m = re.search(r'"(?:conversation_id|conversationId)"\s*:\s*"([a-zA-Z0-9_-]{8,})"', stdout or "")
        if m:
            conversation_id = m.group(1)

    assembled = "\n".join(p for p in ["".join(deltas), *result_texts] if p)
    return conversation_id, assembled


def extract_image_paths_from_text(text: str) -> List[str]:
    if not text:
        return []
    raw_plain = re.sub(r"\\+/", "/", text).replace('\\"', '"')
    json_unescaped = (
        text.replace("\\\\", "\x00")
        .replace("\\/", "/")
        .replace("\\n", " ")
        .replace("\\r", " ")
        .replace("\\t", " ")
        .replace('\\"', '"')
        .replace("\x00", "\\")
    )

    root_prefix = r"(?:/(?:Users|Volumes|home|var|tmp|private)|[A-Za-z]:[\\/])"
    quoted_re = re.compile(rf"""["'`]({root_prefix}[^"'`\r\n]+?\.(?:png|jpg|jpeg|webp))["'`]""", re.IGNORECASE)
    bare_re = re.compile(rf"""({root_prefix}[^\s"'`<>()\[\]{{}}]+?\.(?:png|jpg|jpeg|webp))""", re.IGNORECASE)

    matches: List[str] = []
    seen = set()

    def _scan(src: str, regex: re.Pattern[str]) -> None:
        for m in regex.finditer(src):
            cand = m.group(1).strip().rstrip(".,;:!?")
            if not cand or cand in seen:
                continue
            if os.path.isfile(cand):
                seen.add(cand)
                matches.append(cand)

    for variant in (raw_plain, json_unescaped):
        _scan(variant, quoted_re)
        _scan(variant, bare_re)
    return matches


def find_generated_brain_image(conversation_id: str, min_time_s: float = 0.0) -> str:
    clean_cid = (conversation_id or "").strip()
    if not re.match(r"^[a-zA-Z0-9_-]{8,}$", clean_cid):
        return ""

    home = Path.home()
    roots = [
        home / ".gemini" / "antigravity-cli" / "brain" / clean_cid,
        home / ".gemini" / "antigravity" / "brain" / clean_cid,
    ]
    valid_exts = {".jpg", ".jpeg", ".png", ".webp"}
    cutoff_s = (min_time_s - 2.0) if min_time_s > 0 else 0.0
    best: Optional[Tuple[float, int, str]] = None

    def _walk(dir_path: Path, depth: int = 0) -> None:
        nonlocal best
        if depth > 3 or not dir_path.is_dir():
            return
        try:
            entries = list(dir_path.iterdir())
        except OSError:
            return
        for entry in entries:
            name = entry.name
            if name in (".system_generated", ".user_uploaded") or name.startswith("."):
                continue
            if entry.is_dir():
                _walk(entry, depth + 1)
            elif entry.is_file() and entry.suffix.lower() in valid_exts:
                try:
                    st = entry.stat()
                except OSError:
                    continue
                if st.st_size <= 0:
                    continue
                if cutoff_s > 0 and st.st_mtime < cutoff_s:
                    continue
                cand_key = (st.st_mtime, st.st_size, str(entry))
                if best is None or cand_key[:2] > best[:2]:
                    best = cand_key

    for rt in roots:
        _walk(rt, 0)
    return best[2] if best else ""


def resolve_generated_image_path(
    expected_out: str = "",
    stdout: str = "",
    stderr: str = "",
    assembled_text: str = "",
    conversation_id: str = "",
    start_time_s: float = 0.0,
    ignored_paths: Sequence[str] = (),
) -> str:
    if expected_out and os.path.isfile(expected_out):
        return expected_out

    ignored_set = {os.path.realpath(p) for p in ignored_paths if p}
    min_fresh_s = (start_time_s - 5.0) if start_time_s > 0 else 0.0
    raw_cands = [
        *extract_image_paths_from_text(assembled_text),
        *extract_image_paths_from_text(stdout),
        *extract_image_paths_from_text(stderr),
    ]
    filtered: List[str] = []
    sep = os.sep
    for p in raw_cands:
        rp = os.path.realpath(p)
        if rp in ignored_set:
            continue
        if f"{sep}.system_generated{sep}" in rp or f"{sep}.user_uploaded{sep}" in rp:
            continue
        if min_fresh_s > 0:
            try:
                if os.stat(rp).st_mtime < min_fresh_s:
                    continue
            except OSError:
                continue
        filtered.append(rp)

    if filtered:
        return filtered[-1]
    return find_generated_brain_image(conversation_id, start_time_s)


def run_agy_prompt_once(
    agy_bin: str,
    stage_dir: Path,
    prompt: str,
    extra_dirs: Sequence[Path] = (),
    timeout_s: int = 240,
) -> Dict[str, Any]:
    add_dir_args: List[str] = []
    seen_dirs = set()
    for d in [stage_dir, *extra_dirs]:
        ds = str(d)
        if ds and ds not in seen_dirs:
            seen_dirs.add(ds)
            add_dir_args.extend(["--add-dir", ds])

    cmd = [
        agy_bin,
        "--output-format",
        "stream-json",
        "--dangerously-skip-permissions",
    ]
    if _agy_supports_effort(agy_bin):
        cmd.extend(["--effort", "low"])
    cmd.extend([
        "--disable-slash-commands",
        *add_dir_args,
        "-p",
        prompt,
    ])

    env = dict(os.environ)
    env["MEOWPET_INTERNAL_AI_GEN"] = "1"
    home_bin = str(Path.home() / ".local" / "bin")
    extra_paths = [home_bin] if sys.platform == "win32" else [home_bin, "/opt/homebrew/bin"]
    env["PATH"] = os.pathsep.join([*extra_paths, env.get("PATH", "")])

    timed_out = False
    try:
        proc = subprocess.run(
            cmd,
            cwd=str(stage_dir),
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            env=env,
            timeout=timeout_s,
        )
        code: Optional[int] = proc.returncode
        stdout = proc.stdout or ""
        stderr = proc.stderr or ""
    except subprocess.TimeoutExpired as exc:
        timed_out = True
        code = None
        stdout = (exc.stdout.decode("utf-8", "replace") if isinstance(exc.stdout, bytes) else (exc.stdout or ""))
        stderr = (exc.stderr.decode("utf-8", "replace") if isinstance(exc.stderr, bytes) else (exc.stderr or ""))
    except OSError as exc:
        raise PipelineError("MODEL_UNAVAILABLE", f"未能启动本机 Antigravity 命令（agy）：{exc}") from exc

    cid, assembled = parse_stream_json_summary(stdout)
    return {
        "code": code,
        "stdout": stdout,
        "stderr": stderr,
        "conversationId": cid,
        "assembledText": assembled,
        "timedOut": timed_out,
    }


def run_agy_sheet_job(
    agy_bin: str,
    stage_dir: Path,
    prompt: str,
    ignored_paths: Sequence[str],
    extra_dirs: Sequence[Path] = (),
    expected_out: str = "",
    timeout_s: int = 180,
    retries: int = 1,
) -> Path:
    last_err: Optional[PipelineError] = None
    for attempt in range(max(0, retries) + 1):
        start_s = time.time()
        res = run_agy_prompt_once(
            agy_bin=agy_bin,
            stage_dir=stage_dir,
            prompt=prompt,
            extra_dirs=extra_dirs,
            timeout_s=timeout_s,
        )
        parsed_err = parse_agy_failure_message(res["code"], res["stdout"], res["stderr"])
        found = resolve_generated_image_path(
            expected_out=expected_out,
            stdout=res["stdout"],
            stderr=res["stderr"],
            assembled_text=res["assembledText"],
            conversation_id=res["conversationId"],
            start_time_s=start_s,
            ignored_paths=ignored_paths,
        )
        if found and os.path.isfile(found):
            return Path(found)

        last_err = parsed_err or (
            PipelineError("TIMEOUT", "模型绘制超时，请稍后重试。")
            if res["timedOut"]
            else PipelineError("MODEL_EMPTY", "模型未能返回有效图像。")
        )
        if res["timedOut"] or last_err.code in ("MODEL_AUTH", "MODEL_INVALID_ARGS"):
            break
        if attempt < retries:
            time.sleep(2.0 + random.random() * 1.5)

    raise last_err or PipelineError("MODEL_EMPTY", "模型未能返回有效图像。")


# ---------------------------------------------------------------------------
# HTTPS Multimodal API Client (`gemini` & `openai-compatible`) with SSRF Guard
# ---------------------------------------------------------------------------


def _is_public_ip(ip_str: str) -> bool:
    try:
        ip_obj = ipaddress.ip_address(ip_str)
    except ValueError:
        return False
    if isinstance(ip_obj, ipaddress.IPv6Address) and ip_obj.ipv4_mapped is not None:
        ip_obj = ip_obj.ipv4_mapped
    if (
        ip_obj.is_private
        or ip_obj.is_loopback
        or ip_obj.is_link_local
        or ip_obj.is_multicast
        or ip_obj.is_reserved
        or ip_obj.is_unspecified
        or not ip_obj.is_global
    ):
        return False
    return True


def validate_public_https_url(raw_url: str) -> str:
    """Strict SSRF validation: HTTPS only, non-internal hostname, and every resolved DNS IP must be globally routable."""
    url = (raw_url or "").strip()
    if not url:
        raise PipelineError("INVALID_URL", "接口地址不能为空。")
    parsed = urllib.parse.urlsplit(url)
    if parsed.scheme.lower() != "https":
        raise PipelineError("SSRF_BLOCKED", "安全限制：仅允许访问加密公网 HTTPS 接口地址。")
    if parsed.username or parsed.password:
        raise PipelineError("SSRF_BLOCKED", "安全限制：接口地址不允许包含内嵌账号凭据。")

    host = (parsed.hostname or "").strip().lower()
    if not host:
        raise PipelineError("INVALID_URL", "接口地址缺少有效主机名。")
    blocked_suffixes = (".local", ".internal", ".localhost", ".lan", ".home.arpa", ".corp", ".intranet")
    if host == "localhost" or host.endswith(blocked_suffixes):
        raise PipelineError("SSRF_BLOCKED", f"安全限制：禁止访问本机或内网主机（{host}）。")

    # Direct IP literal check
    try:
        ipaddress.ip_address(host)
        if not _is_public_ip(host):
            raise PipelineError("SSRF_BLOCKED", f"安全限制：禁止访问私有或保留网段地址（{host}）。")
        return url
    except ValueError:
        pass

    port = parsed.port or 443
    try:
        infos = socket.getaddrinfo(host, port, proto=socket.IPPROTO_TCP)
    except socket.gaierror as exc:
        raise PipelineError("NETWORK_DNS_ERROR", f"无法解析接口域名（{host}）：{exc}") from exc

    if not infos:
        raise PipelineError("NETWORK_DNS_ERROR", f"域名（{host}）未返回任何可用地址。")

    for info in infos:
        sockaddr = info[4]
        ip_literal = str(sockaddr[0]).split("%")[0]
        if not _is_public_ip(ip_literal):
            raise PipelineError("SSRF_BLOCKED", f"安全限制：域名（{host}）解析到了非公网地址（{ip_literal}），已拦截请求。")
    return url


class _SafeHTTPSRedirectHandler(urllib.request.HTTPRedirectHandler):
    def redirect_request(
        self,
        req: urllib.request.Request,
        fp: Any,
        code: int,
        msg: str,
        headers: Any,
        newurl: str,
    ) -> Optional[urllib.request.Request]:
        abs_url = urllib.parse.urljoin(req.full_url, newurl)
        validate_public_https_url(abs_url)
        return super().redirect_request(req, fp, code, msg, headers, abs_url)


def _https_request_bytes(
    url: str,
    method: str = "POST",
    headers: Optional[Dict[str, str]] = None,
    body: Optional[bytes] = None,
    timeout_s: int = 120,
) -> bytes:
    validate_public_https_url(url)
    ctx = ssl.create_default_context()
    opener = urllib.request.build_opener(
        urllib.request.HTTPSHandler(context=ctx),
        _SafeHTTPSRedirectHandler(),
    )
    req = urllib.request.Request(url, data=body, headers=headers or {}, method=method)
    try:
        with opener.open(req, timeout=timeout_s) as resp:
            return resp.read()
    except urllib.error.HTTPError as exc:
        err_body = ""
        try:
            err_body = exc.read().decode("utf-8", "replace")[:600]
        except Exception:
            pass
        if exc.code in (401, 403):
            raise PipelineError("API_AUTH", f"接口密钥无效或无权限（HTTP {exc.code}）。") from exc
        if exc.code == 429:
            raise PipelineError("API_QUOTA", "接口调用频率受限或额度不足（HTTP 429），请稍后再试。") from exc
        raise PipelineError("API_HTTP_ERROR", f"模型接口请求失败（HTTP {exc.code}）：{err_body}") from exc
    except urllib.error.URLError as exc:
        raise PipelineError("API_NETWORK_ERROR", f"连接模型接口失败：{exc.reason}") from exc
    except socket.timeout as exc:
        raise PipelineError("TIMEOUT", "请求模型接口超时（超过 120 秒）。") from exc


def _extract_image_bytes_from_api_payload(payload: Any, timeout_s: int = 120) -> Optional[bytes]:
    """Extract generated image bytes from Gemini or OpenAI-compatible JSON responses."""
    if not isinstance(payload, dict):
        return None

    # 1. Gemini `candidates[*].content.parts[*].inlineData.data` / `inline_data.data`
    candidates = payload.get("candidates")
    if isinstance(candidates, list):
        for cand in candidates:
            if not isinstance(cand, dict):
                continue
            content = cand.get("content")
            parts = content.get("parts") if isinstance(content, dict) else None
            if not isinstance(parts, list):
                continue
            for part in parts:
                if not isinstance(part, dict):
                    continue
                inline = part.get("inlineData") or part.get("inline_data")
                if isinstance(inline, dict) and isinstance(inline.get("data"), str) and inline["data"].strip():
                    raw_b, _ = decode_data_url_or_b64(inline["data"])
                    return raw_b

    # 2. OpenAI Images API `data[0].b64_json` or `data[0].url`
    data_arr = payload.get("data")
    if isinstance(data_arr, list):
        for item in data_arr:
            if not isinstance(item, dict):
                continue
            if isinstance(item.get("b64_json"), str) and item["b64_json"].strip():
                raw_b, _ = decode_data_url_or_b64(item["b64_json"])
                return raw_b
            if isinstance(item.get("url"), str) and item["url"].strip():
                u = item["url"].strip()
                if u.startswith("data:"):
                    raw_b, _ = decode_data_url_or_b64(u)
                    return raw_b
                return _https_request_bytes(u, method="GET", headers={"User-Agent": "MeowPet-Workshop/1.0"}, timeout_s=timeout_s)

    # 3. OpenAI Chat Completions multimodal `choices[0].message`
    choices = payload.get("choices")
    if isinstance(choices, list):
        for ch in choices:
            if not isinstance(ch, dict):
                continue
            msg = ch.get("message")
            if not isinstance(msg, dict):
                continue
            # OpenRouter / LiteLLM `message.images`
            imgs = msg.get("images")
            if isinstance(imgs, list):
                for im_entry in imgs:
                    if isinstance(im_entry, dict):
                        iu = im_entry.get("image_url") or im_entry.get("imageUrl") or {}
                        u = iu.get("url") if isinstance(iu, dict) else (im_entry.get("url") or im_entry.get("data") or "")
                        if isinstance(u, str) and u.strip():
                            if u.startswith("data:") or not u.startswith("http"):
                                raw_b, _ = decode_data_url_or_b64(u)
                                return raw_b
                            return _https_request_bytes(u, method="GET", headers={"User-Agent": "MeowPet-Workshop/1.0"}, timeout_s=timeout_s)

            content = msg.get("content")
            if isinstance(content, list):
                for part in content:
                    if not isinstance(part, dict):
                        continue
                    iu = part.get("image_url") or part.get("imageUrl")
                    if isinstance(iu, dict) and isinstance(iu.get("url"), str):
                        u = iu["url"].strip()
                        if u.startswith("data:"):
                            raw_b, _ = decode_data_url_or_b64(u)
                            return raw_b
                        if u.startswith("https://"):
                            return _https_request_bytes(u, method="GET", headers={"User-Agent": "MeowPet-Workshop/1.0"}, timeout_s=timeout_s)
                    if isinstance(part.get("data"), str) and part["data"].strip():
                        raw_b, _ = decode_data_url_or_b64(part["data"])
                        return raw_b
            elif isinstance(content, str) and content.strip():
                m_data = re.search(r"(data:image/[a-zA-Z0-9.+-]+;base64,[A-Za-z0-9+/=\s]+)", content)
                if m_data:
                    raw_b, _ = decode_data_url_or_b64(m_data.group(1))
                    return raw_b
                m_url = re.search(r"!\[[^\]]*\]\((https://[^\s)]+)\)", content) or re.search(
                    r"(https://[^\s\"'<>]+\.(?:png|jpg|jpeg|webp)(?:\?[^\s\"'<>]*)?)",
                    content,
                    flags=re.IGNORECASE,
                )
                if m_url:
                    return _https_request_bytes(m_url.group(1), method="GET", headers={"User-Agent": "MeowPet-Workshop/1.0"}, timeout_s=timeout_s)

    return None


def call_gemini_image_api(
    api_key: str,
    prompt: str,
    image_paths: Sequence[Path],
    base_url: str = "",
    model: str = "",
    timeout_s: int = 120,
) -> bytes:
    key = (api_key or os.environ.get("GEMINI_API_KEY") or "").strip()
    if not key:
        raise PipelineError("MISSING_API_KEY", "使用 Gemini 接口直出时请填写有效的 API Key。")

    use_model = (model or "gemini-2.5-flash-image").strip()
    if use_model.startswith("models/"):
        use_model = use_model[len("models/"):]

    root = (base_url or "https://generativelanguage.googleapis.com/v1beta").strip().rstrip("/")
    if ":generateContent" in root:
        endpoint = root
    else:
        if urllib.parse.urlsplit(root).path in ("", "/"):
            root = f"{root}/v1beta"
        endpoint = f"{root}/models/{urllib.parse.quote(use_model, safe='-._')}:generateContent"

    parts: List[Dict[str, Any]] = []
    for p in image_paths:
        b64 = base64.b64encode(p.read_bytes()).decode("ascii")
        parts.append({"inlineData": {"mimeType": "image/png", "data": b64}})
    parts.append({"text": prompt})

    req_obj = {
        "contents": [{"role": "user", "parts": parts}],
        "generationConfig": {"responseModalities": ["TEXT", "IMAGE"]},
    }
    raw_resp = _https_request_bytes(
        url=endpoint,
        method="POST",
        headers={
            "Content-Type": "application/json",
            "x-goog-api-key": key,
            "User-Agent": "MeowPet-Workshop/1.0",
        },
        body=json.dumps(req_obj, ensure_ascii=False).encode("utf-8"),
        timeout_s=timeout_s,
    )
    try:
        parsed = json.loads(raw_resp.decode("utf-8", "replace"))
    except Exception as exc:
        raise PipelineError("API_BAD_JSON", f"Gemini 接口返回格式无法解析：{exc}") from exc

    img_bytes = _extract_image_bytes_from_api_payload(parsed, timeout_s=timeout_s)
    if not img_bytes:
        raise PipelineError("MODEL_EMPTY", "Gemini 接口未在响应中返回图像，请检查模型名称是否支持图像生成。")
    return img_bytes


def _encode_multipart_formdata(
    fields: Sequence[Tuple[str, str]],
    files: Sequence[Tuple[str, str, str, bytes]],
) -> Tuple[bytes, str]:
    boundary = f"----MeowPetBoundary{uuid.uuid4().hex}"
    chunks: List[bytes] = []
    for name, val in fields:
        chunks.append(f"--{boundary}\r\n".encode("utf-8"))
        chunks.append(f'Content-Disposition: form-data; name="{name}"\r\n\r\n'.encode("utf-8"))
        chunks.append(f"{val}\r\n".encode("utf-8"))
    for field_name, filename, content_type, data in files:
        chunks.append(f"--{boundary}\r\n".encode("utf-8"))
        chunks.append(
            f'Content-Disposition: form-data; name="{field_name}"; filename="{filename}"\r\n'
            f"Content-Type: {content_type}\r\n\r\n".encode("utf-8")
        )
        chunks.append(data)
        chunks.append(b"\r\n")
    chunks.append(f"--{boundary}--\r\n".encode("utf-8"))
    return b"".join(chunks), f"multipart/form-data; boundary={boundary}"


def call_openai_compatible_image_api(
    api_key: str,
    prompt: str,
    image_paths: Sequence[Path],
    base_url: str = "",
    model: str = "",
    timeout_s: int = 120,
) -> bytes:
    key = (api_key or os.environ.get("OPENAI_API_KEY") or "").strip()
    if not key:
        raise PipelineError("MISSING_API_KEY", "使用 OpenAI 兼容接口时请填写有效的 API Key。")

    use_model = (model or "gpt-image-1").strip()
    root = (base_url or "https://api.openai.com/v1").strip().rstrip("/")
    if urllib.parse.urlsplit(root).path in ("", "/"):
        root = f"{root}/v1"

    auth_headers = {
        "Authorization": f"Bearer {key}",
        "User-Agent": "MeowPet-Workshop/1.0",
    }

    def _call_images_edits(edits_url: str) -> bytes:
        file_field = "image[]" if len(image_paths) > 1 else "image"
        files_payload = [
            (file_field, p.name, "image/png", p.read_bytes())
            for p in image_paths
        ]
        fields_payload = [
            ("model", use_model),
            ("prompt", prompt),
            ("size", "1024x1024"),
        ]
        body_bytes, content_type = _encode_multipart_formdata(fields_payload, files_payload)
        raw_r = _https_request_bytes(
            url=edits_url,
            method="POST",
            headers={**auth_headers, "Content-Type": content_type},
            body=body_bytes,
            timeout_s=timeout_s,
        )
        parsed_r = json.loads(raw_r.decode("utf-8", "replace"))
        img_b = _extract_image_bytes_from_api_payload(parsed_r, timeout_s=timeout_s)
        if not img_b:
            raise PipelineError("MODEL_EMPTY", "OpenAI 图像编辑接口未返回有效图像。")
        return img_b

    if root.endswith("/images/edits"):
        return _call_images_edits(root)

    chat_url = root if root.endswith("/chat/completions") else f"{root}/chat/completions"
    edits_fallback_url = (
        root[:-len("/chat/completions")] + "/images/edits"
        if root.endswith("/chat/completions")
        else f"{root}/images/edits"
    )

    # Prefer multimodal chat/completions with both reference images (supported by OpenRouter / Gemini-OpenAI gateways)
    # and fall back cleanly to multipart `/images/edits` for native `gpt-image-1` endpoints.
    use_edits_first = use_model.lower().startswith(("gpt-image-", "dall-e"))
    if use_edits_first and image_paths:
        try:
            return _call_images_edits(edits_fallback_url)
        except PipelineError as exc:
            if exc.code in ("API_AUTH", "API_QUOTA", "SSRF_BLOCKED"):
                raise

    content_parts: List[Dict[str, Any]] = [{"type": "text", "text": prompt}]
    for p in image_paths:
        b64 = base64.b64encode(p.read_bytes()).decode("ascii")
        content_parts.append({
            "type": "image_url",
            "image_url": {"url": f"data:image/png;base64,{b64}"},
        })

    chat_body = json.dumps(
        {
            "model": use_model,
            "messages": [{"role": "user", "content": content_parts}],
            "modalities": ["text", "image"],
        },
        ensure_ascii=False,
    ).encode("utf-8")

    try:
        raw_resp = _https_request_bytes(
            url=chat_url,
            method="POST",
            headers={**auth_headers, "Content-Type": "application/json"},
            body=chat_body,
            timeout_s=timeout_s,
        )
        parsed = json.loads(raw_resp.decode("utf-8", "replace"))
        img_bytes = _extract_image_bytes_from_api_payload(parsed, timeout_s=timeout_s)
        if img_bytes:
            return img_bytes
    except PipelineError as exc:
        if exc.code in ("API_AUTH", "API_QUOTA", "SSRF_BLOCKED") or not image_paths:
            raise

    if image_paths:
        return _call_images_edits(edits_fallback_url)
    raise PipelineError("MODEL_EMPTY", "OpenAI 兼容接口未返回有效图像。")


# ---------------------------------------------------------------------------
# Stage B Reference Preparation & Session Persistence
# ---------------------------------------------------------------------------


def prepare_stage_b_references(
    syn: SynthBridge,
    front_path: Path,
    side_path: Optional[Path],
    sleep_path: Optional[Path],
    hold_path: Optional[Path],
    style_atlas_path: Optional[Path],
    refs_dir: Path,
) -> Dict[str, str]:
    refs_dir.mkdir(parents=True, exist_ok=True)
    out: Dict[str, str] = {}

    def _load_rgba(p: Optional[Path]) -> Optional[Image.Image]:
        if p is None or not p.is_file():
            return None
        with Image.open(p) as im:
            im.load()
            return syn._crop_tight(im.convert("RGBA"))

    def _fit_on_white(sp: Image.Image, size: Tuple[int, int] = (512, 512), pad: int = 36) -> Image.Image:
        w, h = size
        bg = Image.new("RGBA", (w, h), (255, 255, 255, 255))
        sc = min((w - pad * 2) / float(max(1, sp.width)), (h - pad * 2) / float(max(1, sp.height)))
        nw, nh = max(1, int(round(sp.width * sc))), max(1, int(round(sp.height * sc)))
        rs = syn._resize_rgba_clean(sp, (nw, nh))
        bg.alpha_composite(rs, ((w - nw) // 2, (h - nh) // 2))
        return bg.convert("RGB")

    def _make_pair_card(sp_a: Image.Image, sp_b: Optional[Image.Image], out_path: Path) -> str:
        w, h = 960, 480
        bg = Image.new("RGBA", (w, h), (255, 255, 255, 255))
        draw = ImageDraw.Draw(bg)
        draw.line([(w // 2, 24), (w // 2, h - 24)], fill=(228, 232, 238, 255), width=2)
        for idx, sp in enumerate((sp_a, sp_b)):
            if sp is None:
                continue
            box_w, box_h = w // 2 - 48, h - 48
            sc = min(box_w / float(max(1, sp.width)), box_h / float(max(1, sp.height)))
            nw, nh = max(1, int(round(sp.width * sc))), max(1, int(round(sp.height * sc)))
            rs = syn._resize_rgba_clean(sp, (nw, nh))
            x0 = idx * (w // 2) + (w // 2 - nw) // 2
            y0 = (h - nh) // 2
            bg.alpha_composite(rs, (x0, y0))
        atomic_save_image(bg.convert("RGB"), out_path, fmt="PNG")
        return str(out_path)

    front_sp = _load_rgba(front_path)
    side_sp = _load_rgba(side_path)
    sleep_sp = _load_rgba(sleep_path)
    hold_sp = _load_rgba(hold_path)

    if front_sp is None:
        return out

    p_front = refs_dir / "anchor_front_white.png"
    atomic_save_image(_fit_on_white(front_sp, (512, 512), 36), p_front, fmt="PNG")
    out["anchor_front_white"] = str(p_front)

    out["anchor_front_side_white"] = (
        _make_pair_card(front_sp, side_sp, refs_dir / "anchor_front_side_white.png") if side_sp is not None else str(p_front)
    )
    out["anchor_front_sleep_white"] = (
        _make_pair_card(front_sp, sleep_sp, refs_dir / "anchor_front_sleep_white.png") if sleep_sp is not None else str(p_front)
    )
    out["anchor_front_hold_white"] = (
        _make_pair_card(front_sp, hold_sp, refs_dir / "anchor_front_hold_white.png") if hold_sp is not None else str(p_front)
    )

    # R05 smooth 8-angle head-tilt guide generated directly from character's own front cell
    front_cell = syn.normalize_view_cell(front_sp)
    front_u8 = np.array(front_cell, dtype=np.uint8)
    _x0, _y0, _x1, _y1 = syn._cell_bbox(front_cell)
    lock_y = min(syn.cell_h, int(round(_y0 + 0.56 * max(1.0, float(_y1 - _y0)))))
    guide_r05 = Image.new("RGBA", (1376, 768), (244, 245, 247, 255))
    angles = [0.0, -4.0, -8.0, -12.0, -15.0, -11.0, -7.0, -4.0]
    cw_g, ch_g = 344, 384
    for idx, ang in enumerate(angles):
        if idx == 0:
            tile = front_cell
        else:
            tile = syn._articulate_cell(
                front_cell,
                angle_deg=ang,
                head_dx=ang * 0.18,
                waist_frac=0.47,
                neck_frac=0.26,
                bottom_excl=200,
            )
            ta = np.array(tile, dtype=np.uint8)
            ta[lock_y:, :, :] = front_u8[lock_y:, :, :]
            tile = Image.fromarray(ta, "RGBA")
        rs = syn._resize_rgba_clean(tile, (300, 325))
        gx, gy = idx % 4, idx // 4
        guide_r05.alpha_composite(rs, (gx * cw_g + (cw_g - 300) // 2, gy * ch_g + (ch_g - 325) // 2))
    p_g5 = refs_dir / "guide_r05_tilt8.png"
    atomic_save_image(guide_r05.convert("RGB"), p_g5, fmt="PNG")
    out["guide_r05"] = str(p_g5)

    # Optional monochrome pose layout guides from 8x11 style atlas (zero coat color bleed)
    if style_atlas_path and style_atlas_path.is_file():
        try:
            with Image.open(style_atlas_path) as aim:
                aim.load()
                atlas = aim.convert("RGBA")
            if atlas.size == (ATLAS_W, ATLAS_H):
                def _desaturate_cell(cell: Image.Image, keep_yellow: bool = False, keep_pink: bool = False) -> Image.Image:
                    arr = np.array(cell, dtype=np.uint8)
                    a = arr[:, :, 3]
                    r = arr[:, :, 0].astype(np.float32)
                    g = arr[:, :, 1].astype(np.float32)
                    b = arr[:, :, 2].astype(np.float32)
                    lum = np.clip(0.299 * r + 0.587 * g + 0.114 * b, 0.0, 255.0)
                    gray = np.clip(lum * 0.85 + 26.0, 26.0, 238.0).astype(np.uint8)
                    keep_col = np.zeros(a.shape, dtype=bool)
                    if keep_yellow:
                        keep_col |= (a > 120) & (r >= 185) & (g >= 160) & (b <= 135) & ((r - b) >= 75)
                    if keep_pink:
                        keep_col |= (a > 120) & (r >= 145) & ((r - g) >= 30) & (b >= 65)
                    res = arr.copy()
                    for ch_i in range(3):
                        res[:, :, ch_i] = np.where(keep_col, arr[:, :, ch_i], gray)
                    res[a <= 12] = 0
                    return Image.fromarray(res, "RGBA")

                def _render_grid_guide(
                    row_idx: int,
                    cols_list: Sequence[int],
                    grid_cols: int,
                    grid_rows: int,
                    out_name: str,
                    keep_yellow: bool = False,
                    keep_pink: bool = False,
                ) -> str:
                    board = Image.new("RGBA", (1376, 768), (244, 245, 247, 255))
                    cw, ch = 1376 // grid_cols, 768 // grid_rows
                    scale = min((cw - 24) / 192.0, (ch - 24) / 208.0)
                    tw, th = max(1, int(round(192 * scale))), max(1, int(round(208 * scale)))
                    non_empty = 0
                    for idx_c, c_i in enumerate(cols_list):
                        cell = atlas.crop((c_i * 192, row_idx * 208, (c_i + 1) * 192, (row_idx + 1) * 208))
                        if syn._has_visible_foreground(cell, min_pixels=40):
                            non_empty += 1
                        mono = _desaturate_cell(cell, keep_yellow=keep_yellow, keep_pink=keep_pink)
                        rs = syn._resize_rgba_clean(mono, (tw, th))
                        gx, gy = idx_c % grid_cols, idx_c // grid_cols
                        board.alpha_composite(rs, (gx * cw + (cw - tw) // 2, gy * ch + (ch - th) // 2))
                    if non_empty >= len(cols_list):
                        p_out = refs_dir / out_name
                        atomic_save_image(board.convert("RGB"), p_out, fmt="PNG")
                        return str(p_out)
                    return ""

                for gk, r_idx, clist, gc, gr, ky, kp in [
                    ("guide_r01", 1, list(range(8)), 4, 2, True, False),
                    ("guide_r02", 2, list(range(8)), 4, 2, True, False),
                    ("guide_r04", 4, list(range(5)), 3, 2, False, False),
                    ("guide_r07", 7, list(range(6)), 3, 2, False, True),
                    ("guide_r09", 9, list(range(8)), 4, 2, False, False),
                    ("guide_r10", 10, list(range(8)), 4, 2, False, False),
                ]:
                    gp = _render_grid_guide(r_idx, clist, gc, gr, f"{gk}.png", keep_yellow=ky, keep_pink=kp)
                    if gp:
                        out[gk] = gp

                c5_ref = atlas.crop((5 * 192, 4 * 208, 6 * 192, 5 * 208))
                if syn._has_visible_foreground(c5_ref, min_pixels=80):
                    bx0, by0, bx1, by1 = syn._cell_bbox(c5_ref)
                    if (bx1 - bx0) <= 86 and (by1 - by0) >= 150:
                        g4h = _render_grid_guide(4, [5, 6, 7], 3, 1, "guide_r04h.png")
                        if g4h:
                            out["guide_r04h"] = g4h
        except Exception as exc:
            log_err(f"Warning: monochrome pose guide extraction skipped: {exc}")

    return out


def _build_stage_b_job_definitions(
    refs: Dict[str, str],
    front_anchor_path: Path,
    subject_sheet_path: Path,
    asymmetric: bool,
) -> List[Dict[str, Any]]:
    front_ref = refs.get("anchor_front_white") or str(front_anchor_path)
    front_side_ref = refs.get("anchor_front_side_white") or front_ref
    front_sleep_ref = refs.get("anchor_front_sleep_white") or front_ref
    front_hold_ref = refs.get("anchor_front_hold_white") or front_ref
    subj = str(subject_sheet_path)

    def _pose_note(guide_path: str, prop_note: str = "") -> str:
        if guide_path:
            extra = f" ({prop_note})" if prop_note else ""
            return (
                f"- Image #2 (`{guide_path}`) is a **monochrome POSE & GRID LAYOUT GUIDE ONLY** — "
                f"copy ONLY the grid cell arrangement, body poses, stride/jump phases, head angles, and scale rhythm{extra}; "
                "draw 100% Image #1's character species, markings, colors, ears, eyes, and art style!"
            )
        return f"- Image #2 (`{subj}`) shows the original subject photos to keep all markings and proportions 100% accurate."

    jobs: List[Dict[str, Any]] = [
        {
            "key": "r01",
            "cols": 4,
            "rows": 2,
            "imagePaths": [front_side_ref, refs.get("guide_r01") or subj],
            "prompt": build_agy_single_call_prompt(
                role_title="8-frame rightward running/galloping sprite sheet (R01)",
                image_paths=[front_side_ref, refs.get("guide_r01") or subj],
                image_name="sheet_r01_run_right8",
                image_descriptions=[
                    f"- Image #1 (`{front_side_ref}`) is the **STRICT Character & Style Anchor** (front + right side profile).",
                    _pose_note(refs.get("guide_r01", ""), "plus a small bright yellow butterfly fluttering just ahead on the right"),
                ],
                layout_instruction="`16:9` widescreen **`4×2` grid** (4 columns × 2 rows = 8 frames, row-major) on pure flat `#00FF00`",
                frame_instructions=[
                    "- ALL 8 frames show the character genuinely **RUNNING & GALLOPING energetically toward the RIGHT (`+X`)** chasing a small bright yellow butterfly fluttering ahead on the right!",
                    "- **Row 1**: (1) low gather crouch -> (2) powerful hind-leg push-off -> (3) full horizontal airborne gallop stretch -> (4) playful leap batting toward the yellow butterfly.",
                    "- **Row 2**: (5) fast low forward dash -> (6) springy mid-run push-off -> (7) buoyant stride -> (8) energetic landing looping back to frame 1.",
                    "- Maintain 100% uniform character scale across all 8 frames.",
                ],
            ),
        },
    ]

    if asymmetric:
        jobs.append({
            "key": "r02",
            "cols": 4,
            "rows": 2,
            "imagePaths": [front_side_ref, refs.get("guide_r02") or subj],
            "prompt": build_agy_single_call_prompt(
                role_title="8-frame leftward running/galloping sprite sheet (R02 — asymmetric markings)",
                image_paths=[front_side_ref, refs.get("guide_r02") or subj],
                image_name="sheet_r02_run_left8",
                image_descriptions=[
                    f"- Image #1 (`{front_side_ref}`) is the **STRICT Character & Style Anchor** (preserve exact asymmetric left-side coat markings without mirroring!).",
                    _pose_note(refs.get("guide_r02", ""), "plus a small bright yellow butterfly fluttering ahead on the left"),
                ],
                layout_instruction="`16:9` widescreen **`4×2` grid** (4 columns × 2 rows = 8 frames, row-major) on pure flat `#00FF00`",
                frame_instructions=[
                    "- ALL 8 frames show the character genuinely **RUNNING & GALLOPING energetically toward the LEFT (`-X`)** chasing a small bright yellow butterfly ahead on the left!",
                    "- **Row 1**: gather crouch -> hind-leg push-off -> full airborne gallop stretch -> playful leap batting at butterfly.",
                    "- **Row 2**: fast low forward dash -> springy push-off bound -> buoyant stride -> energetic landing looping smoothly to frame 1.",
                    "- Keep asymmetric face/body patches anatomically faithful on the character's true left flank!",
                ],
            ),
        })

    jobs.extend([
        {
            "key": "r00_r03",
            "cols": 4,
            "rows": 2,
            "imagePaths": [front_ref, subj],
            "prompt": build_agy_single_call_prompt(
                role_title="2-row seated idle-blink (R00) + polite-nod (R03) sprite sheet",
                image_paths=[front_ref, subj],
                image_name="sheet_r00_r03_blink_nod",
                image_descriptions=[
                    f"- Image #1 (`{front_ref}`) is the **STRICT Character & Style Anchor** — keep exact front seated body, BOTH front paws planted on ground, and tail curled low on viewer-RIGHT!",
                    f"- Image #2 (`{subj}`) confirms true eye color and facial markings.",
                ],
                layout_instruction="`16:9` widescreen **`4×2` grid** (4 columns × 2 rows = 8 frames) on pure flat `#00FF00`",
                frame_instructions=[
                    "- **TOP ROW (4 frames = R00 Idle Breathing & Gentle Eye Blink)**: Col 1 eyes wide open -> Col 2 half-closed mid-blink -> Col 3 fully closed serene blink arcs -> Col 4 three-quarter opening.",
                    "- **BOTTOM ROW (4 frames = R03 Polite Greeting Nod + Smile-Blink, paws planted on ground, NO paw raise!)**: Col 1 upright open eyes -> Col 2 slight ~5% head nod + half-closed smiling eyelids -> Col 3 deeper ~8% head nod + happy closed smile-blink arcs -> Col 4 smoothly lifting head back upright.",
                ],
            ),
        },
        {
            "key": "r04",
            "cols": 3,
            "rows": 2,
            "imagePaths": [front_side_ref, refs.get("guide_r04") or subj],
            "prompt": build_agy_single_call_prompt(
                role_title="5-stage natural jump sprite sheet (R04)",
                image_paths=[front_side_ref, refs.get("guide_r04") or subj],
                image_name="sheet_r04_jump5",
                image_descriptions=[
                    f"- Image #1 (`{front_side_ref}`) is the **STRICT Character & Style Anchor**.",
                    _pose_note(refs.get("guide_r04", "")),
                ],
                layout_instruction="`16:9` widescreen **`3×2` grid with EXACTLY 5 jump frames (bottom-right 6th slot 100% EMPTY `#00FF00`)** on pure flat `#00FF00`",
                frame_instructions=[
                    "- **Top Row**: (c0) coiled low 4-paw crouch -> (c1) explosive upward takeoff stretch -> (c2) graceful mid-air jump apex with all 4 paws tucked off ground.",
                    "- **Bottom Row**: (c3) diving downward landing approach -> (c4) soft cushioned 4-paw landing -> **(6th slot EMPTY `#00FF00` green)**.",
                ],
            ),
        },
        {
            "key": "r04h",
            "cols": 3,
            "rows": 1,
            "imagePaths": [front_hold_ref, refs.get("guide_r04h") or subj],
            "prompt": build_agy_single_call_prompt(
                role_title="3-frame slim vertical scruff-held dangling sprite strip (R04H)",
                image_paths=[front_hold_ref, refs.get("guide_r04h") or subj],
                image_name="sheet_r04h_hold3",
                image_descriptions=[
                    f"- Image #1 (`{front_hold_ref}`) shows the **STRICT Character & Style Anchor** (front face + slim scruff-held pose).",
                    _pose_note(refs.get("guide_r04h", ""), "ultra-slim vertical elongated scruff-dangled strip"),
                ],
                layout_instruction="`16:9` widescreen **`3×1` horizontal strip** (3 tall slim frames side-by-side) on pure flat `#00FF00`",
                frame_instructions=[
                    "- ALL 3 frames depict an **ULTRA-SLIM, TALL, ELONGATED VERTICAL DANGLING STRIP** facing forward (narrow relaxed body, paws & hind legs hanging straight down — NEVER sitting, **ABSOLUTELY NO human hand, NO fingers, NO collar, NO leash!**).",
                    "- **Col 1 (c5)**: straight plumb vertical dangle -> **Col 2 (c6)**: head pinned top-center, lower torso/legs/tail swaying viewer-LEFT -> **Col 3 (c7)**: head pinned top-center, lower torso/legs/tail swaying viewer-RIGHT.",
                ],
            ),
        },
        {
            "key": "r05",
            "cols": 4,
            "rows": 2,
            "imagePaths": [front_ref, refs.get("guide_r05") or subj],
            "prompt": build_agy_single_call_prompt(
                role_title="8-frame smooth continuous puzzled head-tilt sprite sheet (R05)",
                image_paths=[front_ref, refs.get("guide_r05") or subj],
                image_name="sheet_r05_puzzled8",
                image_descriptions=[
                    f"- Image #1 (`{front_ref}`) is the **STRICT Character & Style Anchor**.",
                    f"- Image #2 (`{refs.get('guide_r05') or subj}`) shows the **EXACT smooth single-peak head-tilt angle progression** (0°, 4°, 8°, 12°, 15°, 11°, 7°, 4° toward viewer-LEFT).",
                ],
                layout_instruction="`16:9` widescreen **`4×2` grid** (4 columns × 2 rows = 8 frames, row-major) on pure flat `#00FF00`",
                frame_instructions=[
                    "- **ABSOLUTELY ZERO question mark `?` symbols or speech bubbles anywhere in the artwork!**",
                    "- Seated torso, front paws, and viewer-right tail stay 100% motionless; ONLY the head tilts smoothly: Row 1 (0°, 4°, 8°, 12°), Row 2 (15° peak, 11°, 7°, 4°).",
                ],
            ),
        },
        {
            "key": "r06_r08",
            "cols": 4,
            "rows": 2,
            "imagePaths": [front_sleep_ref, subj],
            "prompt": build_agy_single_call_prompt(
                role_title="2-row curled sleep (R06) + attentive front reading (R08) sprite sheet",
                image_paths=[front_sleep_ref, subj],
                image_name="sheet_r06_r08_sleep_read",
                image_descriptions=[
                    f"- Image #1 (`{front_sleep_ref}`) shows the **STRICT Character & Style Anchor** (left: front seated pose for Row 2; right: cozy curled sleep pose for Row 1).",
                    f"- Image #2 (`{subj}`) confirms true markings and colors.",
                ],
                layout_instruction="`16:9` widescreen **`4×2` grid** (4 columns × 2 rows = 8 frames) on pure flat `#00FF00`",
                frame_instructions=[
                    "- **TOP ROW (4 frames = R06 Cozy Curled Sleeping / Resting)**: compact horizontal curled oval asleep low on floor, eyes gently closed, calm breathing cycle.",
                    "- **BOTTOM ROW (4 frames = R08 Calm Attentive Front Reading & Blink)**: exact seated orientation as Image #1 LEFT (NEVER mirror torso, NEVER back view), gently looking slightly downward reading with a soft blink on Col 3.",
                ],
            ),
        },
        {
            "key": "r07",
            "cols": 3,
            "rows": 2,
            "imagePaths": [front_side_ref, refs.get("guide_r07") or subj],
            "prompt": build_agy_single_call_prompt(
                role_title="6-frame active pink yarn-ball play sprite sheet (R07)",
                image_paths=[front_side_ref, refs.get("guide_r07") or subj],
                image_name="sheet_r07_yarn6",
                image_descriptions=[
                    f"- Image #1 (`{front_side_ref}`) is the **STRICT Character & Style Anchor**.",
                    _pose_note(refs.get("guide_r07", ""), "keep the toy a crisp bright pink wound yarn ball with dark outline"),
                ],
                layout_instruction="`16:9` widescreen **`3×2` grid** (3 columns × 2 rows = 6 frames, row-major) on pure flat `#00FF00`",
                frame_instructions=[
                    "- ALL 6 frames show active play with a bright pink yarn ball: (c0) poised raising paw -> (c1) batting/rolling pink yarn ball -> (c2) leaning forward tapping ball -> (c3) catching ball between both front paws -> (c4) joyful mini-pounce holding ball -> (c5) rising smoothly cradling ball.",
                ],
            ),
        },
        {
            "key": "r09",
            "cols": 4,
            "rows": 2,
            "imagePaths": [front_ref, refs.get("guide_r09") or subj],
            "prompt": build_agy_single_call_prompt(
                role_title="8-frame clockwise right-semicircle seated gaze sprite sheet (R09: 0°..157.5°)",
                image_paths=[front_ref, refs.get("guide_r09") or subj],
                image_name="sheet_r09_gaze_right8",
                image_descriptions=[
                    f"- Image #1 (`{front_ref}`) is the **STRICT Character & Style Anchor** — seated front torso, planted paws, and viewer-right tail stay stationary across ALL 8 frames!",
                    _pose_note(refs.get("guide_r09", ""), "clockwise 0° UP -> 90° RIGHT -> 157.5° DOWN-RIGHT head directions"),
                ],
                layout_instruction="`16:9` widescreen **`4×2` grid** (4 columns × 2 rows = 8 frames, row-major) on pure flat `#00FF00`",
                frame_instructions=[
                    "- Stationary front-seated torso; ONLY head & eyes turn clockwise: Top Row (0° UP, 22.5° UP-RIGHT, 45° UPPER-RIGHT, 67.5° RIGHT-UP), Bottom Row (90° RIGHT profile head, 112.5° RIGHT-DOWN, 135° LOWER-RIGHT, 157.5° DOWN-RIGHT).",
                ],
            ),
        },
        {
            "key": "r10",
            "cols": 4,
            "rows": 2,
            "imagePaths": [front_ref, refs.get("guide_r10") or subj],
            "prompt": build_agy_single_call_prompt(
                role_title="8-frame clockwise left-semicircle seated gaze sprite sheet (R10: 180°..337.5°)",
                image_paths=[front_ref, refs.get("guide_r10") or subj],
                image_name="sheet_r10_gaze_left8",
                image_descriptions=[
                    f"- Image #1 (`{front_ref}`) is the **STRICT Character & Style Anchor** — seated front torso, planted paws, and viewer-right tail stay stationary across ALL 8 frames!",
                    _pose_note(refs.get("guide_r10", ""), "clockwise 180° DOWN -> 270° LEFT -> 337.5° UP-LEFT head directions"),
                ],
                layout_instruction="`16:9` widescreen **`4×2` grid** (4 columns × 2 rows = 8 frames, row-major) on pure flat `#00FF00`",
                frame_instructions=[
                    "- Stationary front-seated torso; ONLY head & eyes turn clockwise: Top Row (180° DOWN, 202.5° DOWN-LEFT, 225° LOWER-LEFT, 247.5° LEFT-DOWN), Bottom Row (270° LEFT profile head, 292.5° LEFT-UP, 315° UPPER-LEFT, 337.5° UP-LEFT).",
                ],
            ),
        },
    ])
    return jobs


def persist_cartoon_session(
    session_dir: Path,
    session_id: str,
    detected_kind: str,
    raw_sheet_im: Image.Image,
    keyed_sheet_im: Image.Image,
    anchor_items: Sequence[Dict[str, Any]],
    extra_ai_sheets: Optional[Dict[str, Dict[str, Any]]] = None,
    preview_items_override: Optional[List[Dict[str, Any]]] = None,
    summary: Optional[Dict[str, Any]] = None,
    extra_fields: Optional[Dict[str, Any]] = None,
) -> Dict[str, Any]:
    """Save session images + `session.json` (ready for `photo-synthesizer.py --build`) and format return payload."""
    session_dir.mkdir(parents=True, exist_ok=True)
    raw_sheet_path = session_dir / "raw_sheet.png"
    keyed_sheet_path = session_dir / "keyed_sheet.png"
    atomic_save_image(raw_sheet_im, raw_sheet_path, fmt="PNG")
    atomic_save_image(keyed_sheet_im, keyed_sheet_path, fmt="PNG")
    if detected_kind == "sheet-8x11":
        atomic_save_image(keyed_sheet_im, session_dir / "spritesheet.png", fmt="PNG")

    by_key: Dict[str, Dict[str, Any]] = {}
    saved_all_anchors: List[Dict[str, Any]] = []
    anchors_dir = session_dir / "anchors"
    anchors_dir.mkdir(parents=True, exist_ok=True)

    for idx, item in enumerate(anchor_items):
        akey = str(item.get("anchorKey") or "")
        fname = f"{akey}.png" if akey in ("front", "side", "sleep", "hold") else f"view_{idx + 1}.png"
        fpath = anchors_dir / fname
        atomic_save_image(item["image"], fpath, fmt="PNG")
        rec = {
            "name": str(item.get("name") or fname),
            "path": str(fpath.resolve()),
            "roleHint": str(item.get("roleHint") or ""),
            "anchorKey": akey,
        }
        saved_all_anchors.append(rec)
        if akey and akey not in by_key:
            by_key[akey] = {**rec, "image": item["image"]}

    front_rec = by_key.get("front") or (
        {**saved_all_anchors[0], "image": anchor_items[0]["image"]} if saved_all_anchors else None
    )
    side_rec = by_key.get("side")
    sleep_rec = by_key.get("sleep")
    hold_rec = by_key.get("hold")

    primary_files: List[Dict[str, Any]] = []
    if front_rec is not None:
        primary_files.append({
            "name": "stylized_front.png",
            "path": front_rec["path"],
            "roleHint": "front",
        })
    if side_rec is not None:
        primary_files.append({
            "name": "stylized_side.png",
            "path": side_rec["path"],
            "roleHint": side_rec["roleHint"] or "right_side",
        })

    ai_sheets_dir = session_dir / "ai_sheets"
    ai_sheets_dir.mkdir(parents=True, exist_ok=True)
    ai_sheets_manifest: Dict[str, Dict[str, Any]] = {}

    if sleep_rec is not None:
        p_sleep = ai_sheets_dir / "anchor_sleep.png"
        shutil.copyfile(sleep_rec["path"], p_sleep)
        ai_sheets_manifest["anchor_sleep"] = {
            "name": "anchor_sleep.png",
            "path": str(p_sleep.resolve()),
            "ext": ".png",
        }
    if hold_rec is not None:
        p_hold = ai_sheets_dir / "anchor_hold.png"
        shutil.copyfile(hold_rec["path"], p_hold)
        ai_sheets_manifest["anchor_hold"] = {
            "name": "anchor_hold.png",
            "path": str(p_hold.resolve()),
            "ext": ".png",
        }

    if extra_ai_sheets:
        for skey, sinfo in extra_ai_sheets.items():
            ext = str(sinfo.get("ext") or ".png")
            dst = ai_sheets_dir / f"{skey}{ext}"
            if "bytes" in sinfo and sinfo["bytes"]:
                atomic_write_bytes(dst, sinfo["bytes"])
            elif "path" in sinfo and os.path.isfile(str(sinfo["path"])):
                shutil.copyfile(str(sinfo["path"]), dst)
            ai_sheets_manifest[skey] = {
                "name": dst.name,
                "path": str(dst.resolve()),
                "ext": ext,
                "cols": sinfo.get("cols"),
                "rows": sinfo.get("rows"),
                "elapsedMs": sinfo.get("elapsedMs", 0),
            }

    if preview_items_override is not None:
        previews = preview_items_override
    else:
        previews = []
        for key in ("front", "side", "sleep", "hold"):
            rec_k = by_key.get(key)
            if rec_k is not None:
                previews.append({
                    "key": key,
                    "label": ANCHOR_LABELS[key],
                    "path": rec_k["path"],
                    "dataUrl": image_to_data_url(rec_k["image"], max_dim=360),
                })
        if not previews and front_rec is not None:
            previews.append({
                "key": "front",
                "label": "正面",
                "path": front_rec["path"],
                "dataUrl": image_to_data_url(front_rec["image"], max_dim=360),
            })

    sheet_preview_url = image_to_data_url(keyed_sheet_im, max_dim=640)
    final_summary = summary or {"mode": "fast", "elapsedMs": 0, "stageBCount": 0}

    session_doc = {
        "schema": "meowpet-cartoon-session/v1",
        "sessionId": session_id,
        "sessionDir": str(session_dir.resolve()),
        "detectedKind": detected_kind,
        "sheetPath": str(keyed_sheet_path.resolve()),
        "rawSheetPath": str(raw_sheet_path.resolve()),
        "primaryFiles": primary_files,
        "allAnchorFiles": saved_all_anchors,
        "anchors": {k: v["path"] for k, v in by_key.items()},
        "aiSheets": ai_sheets_manifest,
        "sheetPreviewDataUrl": sheet_preview_url,
        "previews": previews,
        "summary": final_summary,
        "createdAt": int(time.time()),
    }
    if extra_fields:
        session_doc.update(extra_fields)
    atomic_write_json(session_dir / "session.json", session_doc)

    resp: Dict[str, Any] = {
        "ok": True,
        "sessionId": session_id,
        "sessionDir": str(session_dir.resolve()),
        "detectedKind": detected_kind,
        "sheetPath": str(keyed_sheet_path.resolve()),
        "sheetPreviewDataUrl": sheet_preview_url,
        "previews": [
            {"key": p["key"], "label": p["label"], "dataUrl": p["dataUrl"]}
            for p in previews
        ],
        "summary": final_summary,
    }
    if extra_fields:
        resp.update(extra_fields)
    return resp


# ---------------------------------------------------------------------------
# Row Redraw Frame Extraction & `192×208` Baseline-Aligned Normalization
# ---------------------------------------------------------------------------


def _split_band_into_k_columns(syn: SynthBridge, band_im: Image.Image, k: int) -> List[Image.Image]:
    if k <= 1:
        return [band_im]
    arr = np.array(band_im.convert("RGBA"), dtype=np.uint8)
    fg = arr[:, :, 3] > 16
    bh, bw = fg.shape
    col_mass = fg.sum(axis=0)

    cuts = [0]
    for i in range(1, k):
        center = bw * (i / float(k))
        span = bw * (0.34 / float(k))
        lo = max(cuts[-1] + 8, int(round(center - span)))
        hi = min(bw - (k - i) * 8, int(round(center + span)))
        if hi <= lo + 2:
            cuts.append(int(round(center)))
        else:
            gx, _gval, _ok = find_clean_valley(col_mass, lo, hi, min_side_area=20)
            cuts.append(gx)
    cuts.append(bw)

    cells: List[Image.Image] = []
    for i in range(k):
        x0, x1 = cuts[i], cuts[i + 1]
        if x1 <= x0:
            cells.append(Image.new("RGBA", (16, bh), (0, 0, 0, 0)))
        else:
            cells.append(band_im.crop((x0, 0, x1, bh)))
    return cells


def extract_row_frames(
    syn: SynthBridge,
    raw_im: Image.Image,
    row_spec: Dict[str, Any],
    orig_path: Optional[Path] = None,
) -> List[Image.Image]:
    """
    Auto-matte (chroma green `#00FF00` / pure white `#FFFFFF` / transparent) and split a single-row sheet
    across supported layouts: single horizontal strip (`N×1`), `3×1` strip, `2×2`, `3×2` (incl. 5-frame R04), or `4×2` grid.
    """
    expected = int(row_spec["count"])
    code = str(row_spec["code"])
    keep_butterfly = code in ("R01", "R02")

    keyed = matte_image_auto(syn, raw_im, orig_path=orig_path, keep_yellow_butterfly=keep_butterfly)
    if not syn._has_visible_foreground(keyed, min_pixels=32):
        raise PipelineError("EMPTY_ROW_IMAGE", "重绘图像去背后未检测到有效角色帧，请检查图片内容。")

    arr = np.array(keyed, dtype=np.uint8)
    fg = arr[:, :, 3] > 16
    h, w = fg.shape
    aspect = w / float(max(1, h))

    # Decide between 1-row horizontal strip vs 2-row grid
    row_mass = fg.sum(axis=1)
    gy, gy_val, gy_both = find_clean_valley(row_mass, int(h * 0.30), int(h * 0.70), min_side_area=50)
    has_two_rows = (
        expected >= 4
        and code != "R04H"
        and aspect < max(2.45, expected * 0.55)
        and gy_both
        and float(gy_val) <= max(10.0, w * 0.045)
    )

    raw_cells: List[Image.Image] = []
    if has_two_rows:
        top_band = keyed.crop((0, 0, w, gy))
        bot_band = keyed.crop((0, gy, w, h))
        grid_cols = int(row_spec["grid"][0])  # 2 for R03, 3 for R00/R04/R06/R07/R08, 4 for R01/R02/R05/R09/R10
        top_cells = _split_band_into_k_columns(syn, top_band, grid_cols)
        bot_cells = _split_band_into_k_columns(syn, bot_band, grid_cols)
        raw_cells = [*top_cells, *bot_cells][:expected]
    else:
        raw_cells = _split_band_into_k_columns(syn, keyed, expected)

    # Filter & fallback to connected-component splitting if valley cells merged figures
    valid_cells = [c for c in raw_cells if syn._has_visible_foreground(c, min_pixels=24)]
    if len(valid_cells) < max(1, expected - 1):
        cc_pieces = [p for p in syn._split_combined_views(keyed) if syn._has_visible_foreground(p, min_pixels=24)]
        if len(cc_pieces) >= len(valid_cells):
            valid_cells = cc_pieces[:expected]

    if not valid_cells:
        raise PipelineError("ROW_SPLIT_FAILED", "未能从该行图像中切分出有效动作帧。")

    # Pad gracefully if fewer frames were drawn than expected so no empty flicker slot appears
    while len(valid_cells) < expected:
        valid_cells.append(valid_cells[-1].copy())
    return valid_cells[:expected]


def normalize_row_frames_to_cells(
    syn: SynthBridge,
    frames: Sequence[Image.Image],
    row_spec: Dict[str, Any],
    ref_cell: Optional[Image.Image] = None,
    cell_size: Tuple[int, int] = (CELL_W, CELL_H),
) -> List[Image.Image]:
    """
    Normalize extracted row frames to `192×208` transparent cells with uniform row scale and accurate foot-baseline alignment.
    """
    cw, ch = cell_size
    code = str(row_spec["code"])

    # Determine reference character baseline & height from target sprite sheet's R00C0 if available
    baseline_y = int(round(ch * (196.0 / 208.0)))
    ref_h = int(round(ch * (164.0 / 208.0)))
    if ref_cell is not None and syn._has_visible_foreground(ref_cell, min_pixels=32):
        rx0, ry0, rx1, ry1 = syn._cell_bbox(ref_cell)
        if (ry1 - ry0) >= int(ch * 0.35):
            baseline_y = int(np.clip(ry1, int(ch * 0.84), ch - 4))
            ref_h = int(np.clip(ry1 - ry0, int(ch * 0.48), int(ch * 0.90)))

    tight_frames: List[Image.Image] = []
    heights: List[int] = []
    widths: List[int] = []
    for fr in frames:
        cleaned = _prune_thin_bar_components(syn.filter_isolated_noise(fr))
        t = syn._crop_tight(cleaned)
        tight_frames.append(t)
        if syn._has_visible_foreground(t, min_pixels=16):
            heights.append(t.height)
            widths.append(t.width)

    if not heights:
        return [Image.new("RGBA", (cw, ch), (0, 0, 0, 0)) for _ in frames]

    med_h = float(np.median(heights))
    med_w = float(np.median(widths))
    max_h = float(max(heights))
    max_w = float(max(widths))

    pad_x = max(6, int(round(cw * (10.0 / 192.0))))
    avail_w = max(16, cw - pad_x * 2)
    avail_h = max(16, baseline_y - max(6, int(round(ch * (10.0 / 208.0)))))

    if code == "R04H":
        # Tall slim vertical dangling strip: pin scruff/head near top and stretch cleanly to baseline
        target_h = min(ch - 16, max(ref_h, int(round(ch * 0.85))))
        base_scale = target_h / max(1.0, med_h)
        max_fit = min((cw - 16) / max(1.0, max_w), (ch - 12) / max(1.0, max_h))
        row_scale = min(base_scale, max_fit)
        top_pin_y = max(6, (ch - int(round(med_h * row_scale))) // 2)
        out_cells: List[Image.Image] = []
        for t in tight_frames:
            nw = max(1, int(round(t.width * row_scale)))
            nh = max(1, int(round(t.height * row_scale)))
            rs = syn._resize_rgba_clean(t, (nw, nh))
            canvas = Image.new("RGBA", (cw, ch), (0, 0, 0, 0))
            px = (cw - nw) // 2
            py = max(2, min(ch - nh, top_pin_y))
            canvas.alpha_composite(rs, (px, py))
            out_cells.append(canvas)
        return out_cells

    if code == "R06":
        # Curled low sleeping silhouette: match width comfortably without over-inflating height
        target_w = min(avail_w, max(int(round(cw * 0.72)), int(round(ref_h * 0.92))))
        base_scale = min(target_w / max(1.0, med_w), (ref_h * 0.72) / max(1.0, med_h))
    else:
        base_scale = ref_h / max(1.0, med_h)

    max_fit_scale = min(avail_w / max(1.0, max_w), avail_h / max(1.0, max_h))
    row_scale = min(base_scale, max_fit_scale)

    # Subtle natural jump elevation for R04 apex while C0 & C4 stay strictly foot-aligned
    jump_lifts = [0, int(round(ch * 0.03)), int(round(ch * 0.08)), int(round(ch * 0.03)), 0]

    out_cells = []
    for idx, t in enumerate(tight_frames):
        nw = max(1, int(round(t.width * row_scale)))
        nh = max(1, int(round(t.height * row_scale)))
        rs = syn._resize_rgba_clean(t, (nw, nh))
        canvas = Image.new("RGBA", (cw, ch), (0, 0, 0, 0))
        px = (cw - nw) // 2
        lift = jump_lifts[idx] if (code == "R04" and idx < len(jump_lifts)) else 0
        py = max(2, min(ch - nh, baseline_y - lift - nh))
        canvas.alpha_composite(rs, (px, py))
        out_cells.append(canvas)
    return out_cells


def render_frames_preview_strip(frames: Sequence[Image.Image]) -> Image.Image:
    n = max(1, len(frames))
    cw = frames[0].width if frames else CELL_W
    ch = frames[0].height if frames else CELL_H
    gap = 8
    pad = 12
    strip = Image.new("RGBA", (pad * 2 + n * cw + (n - 1) * gap, pad * 2 + ch), (0, 0, 0, 0))
    for i, fr in enumerate(frames):
        strip.alpha_composite(fr.convert("RGBA"), (pad + i * (cw + gap), pad))
    return strip


# ---------------------------------------------------------------------------
# 6 CLI Action Implementations
# ---------------------------------------------------------------------------


_FINE_BATCHES: Dict[int, Dict[str, Any]] = {
    1: {"title": "基础与走动", "cells": [], "poses": [
        ("左上", "idle_open", "待机睁眼", "正面端坐待机（睁眼注视，双前爪稳踩地面，尾巴低卷右侧）", "Front-facing upright seated idle with bright open eyes, front paws planted neatly, tail low on viewer-right"),
        ("右上", "idle_blink", "温柔眨眼", "正面温柔眨眼（闭眼或半眯笑眼，端坐躯干与左上保持一致）", "Front-facing gentle closed-eye / half-smile blink, keeping identical seated body as Top-Left"),
        ("左下", "walk_right", "向右走", "向右走侧身（面朝右方 +X 轻快迈步，重点如实展示右侧身花纹）", "Right-facing (+X) full-body side walking stride showing true RIGHT-flank markings"),
        ("右下", "walk_left", "向左走", "向左走侧身（面朝左方 -X 轻快迈步，重点如实展示左侧身花纹，严禁直接水平镜像！）", "Left-facing (-X) full-body side walking stride showing true LEFT-flank markings — NEVER horizontally mirror Bottom-Left!"),
    ]},
    2: {"title": "互动与动态", "cells": [(3, 2), (4, 2), (4, 5), (5, 5)], "poses": [
        ("左上", "wave", "举爪招手", "正面端坐开心举爪招手打招呼", "Front-seated cheerful raised-paw waving greeting"),
        ("右上", "jump", "腾空跳跃", "蓄力跃起四爪离地轻盈腾空跳", "Energetic mid-air jump leap with all four paws off the ground"),
        ("左下", "hold", "拎起垂挂", "被无形拎起后颈呈细长竖直自然垂挂（四肢自然下垂，严禁画人手、手指或绳子）", "Slim vertical elongated scruff-dangled pose facing forward, limbs hanging straight down — NO human hand, fingers, collar, or rope"),
        ("右下", "tilt", "困惑歪头", "正面端坐晕眩或困惑好奇歪头（严禁画问号气泡或文字）", "Front-seated cute puzzled / dizzy head-tilt — ZERO question-mark symbols or speech bubbles"),
    ]},
    3: {"title": "工作与小憩", "cells": [(6, 2), (7, 1), (8, 2), (9, 1)], "poses": [
        ("左上", "sleep", "蜷缩趴睡", "低伏地面团成紧凑横向椭圆形蜷缩安静趴睡（闭眼熟睡）", "Cozy compact horizontal curled oval sleeping low on ground with eyes closed"),
        ("右上", "yarn", "扑玩毛线", "俯身双爪开心扑玩拨弄一颗亮粉色毛线球（工作态）", "Playfully pouncing / batting a bright pink wound yarn ball with front paws"),
        ("左下", "read", "低头审阅", "正面安静端坐微微低头专注审阅阅读", "Calm front-seated pose with head gently bowed reading / reviewing attentively"),
        ("右下", "gaze", "好奇注视", "正面端坐躯干不动，抬头向上或侧望好奇注视", "Front-seated stationary body looking upward / sideways with curious gaze"),
    ]},
}


def _parse_fine_batch_req(config: Dict[str, Any]) -> Tuple[str, int, int]:
    mode = str(cfg_get(config, "mode", default="fast") or "fast").strip().lower()
    bt, bi = int(cfg_get(config, "batchTotal", "batch_total", default=0) or 0), int(cfg_get(config, "batchIndex", "batch_index", default=0) or 0)
    fine3 = (bt == 3) or (mode == "full" and bi in (1, 2, 3))
    return ("full" if (fine3 or mode == "full") else "fast", (bi if bi in (1, 2, 3) else 1), (3 if fine3 else 1))


def _resolve_cartoon_session(config: Dict[str, Any]) -> Tuple[str, Path]:
    raw_sid = str(cfg_get(config, "sessionId", "session_id", default="") or "").strip()
    sid = raw_sid if re.match(r"^[A-Za-z0-9_-]{1,64}$", raw_sid) else f"cs-{uuid.uuid4().hex[:12]}"
    raw_dir = str(cfg_get(config, "session_dir", "sessionDir", default="") or "").strip()
    if raw_dir:
        sdir = Path(raw_dir).expanduser().resolve()
    else:
        mhome = Path(os.environ.get("MEOW_PET_HOME", "") or (Path.home() / ".meow-pet")).expanduser()
        c_dir, leg_dir = mhome / "cache" / "cartoon-sessions" / sid, mhome / "sessions" / sid
        sdir = (c_dir if (c_dir.is_dir() or (not leg_dir.is_dir() and c_dir.parent.is_dir())) else leg_dir).resolve()
    sdir.mkdir(parents=True, exist_ok=True)
    return sid, sdir


def _render_2x2_white_card(syn: SynthBridge, poses4: Sequence[Image.Image], out_png: Path, size: int = 768) -> Path:
    bg, half, pad = Image.new("RGBA", (size, size), (255, 255, 255, 255)), size // 2, 30
    for idx, sp in enumerate(list(poses4)[:4]):
        tight = syn._crop_tight(sp.convert("RGBA")) if syn._has_visible_foreground(sp, min_pixels=16) else sp.convert("RGBA")
        sc = min((half - pad * 2) / float(max(1, tight.width)), (half - pad * 2) / float(max(1, tight.height)))
        nw, nh = max(1, int(round(tight.width * sc))), max(1, int(round(tight.height * sc)))
        bg.alpha_composite(syn._resize_rgba_clean(tight, (nw, nh)), ((idx % 2) * half + (half - nw) // 2, (idx // 2) * half + (half - nh) // 2))
    atomic_save_image(bg.convert("RGB"), out_png, fmt="PNG")
    return out_png


def _export_fine_lock_and_guide(config: Dict[str, Any], syn: SynthBridge, session_dir: Path, batch_index: int, lock_out: Path, guide_out: Path) -> bool:
    b1_raw, b1_dir = session_dir / "batch_1_raw.png", session_dir / "batches" / "batch_1"
    if b1_raw.is_file():
        shutil.copyfile(b1_raw, lock_out)
    elif all((b1_dir / f"pose_{i}.png").is_file() for i in range(4)):
        p4: List[Image.Image] = []
        for i in range(4):
            with Image.open(b1_dir / f"pose_{i}.png") as pim:
                pim.load()
                p4.append(pim.convert("RGBA"))
        _render_2x2_white_card(syn, p4, lock_out)
    else:
        return False
    here, mhome = Path(__file__).resolve().parent.parent, Path(os.environ.get("MEOW_PET_HOME", "") or (Path.home() / ".meow-pet")).expanduser()
    _, _, style_atlas = _locate_style_source(config)
    atlas_im = None
    for cp in (here / "assets/templates/dahei/spritesheet.webp", here / "templates/dahei/spritesheet.webp", mhome / "templates/dahei/spritesheet.webp", mhome / "packs/dahei/spritesheet.webp", style_atlas):
        if cp and Path(cp).is_file():
            with Image.open(cp) as im:
                im.load()
                if im.width >= 1024 and im.height >= 1400:
                    atlas_im = im.convert("RGBA")
                    break
    cells_out: List[Image.Image] = []
    if atlas_im is not None:
        cw, ch = atlas_im.width // 8, atlas_im.height // 11
        for idx_c, (ri, ci) in enumerate(_FINE_BATCHES[batch_index]["cells"]):
            arr = np.array(atlas_im.crop((ci * cw, ri * ch, (ci + 1) * cw, (ri + 1) * ch)), dtype=np.uint8)
            r, g, b, a = arr[:, :, 0].astype(np.float32), arr[:, :, 1].astype(np.float32), arr[:, :, 2].astype(np.float32), arr[:, :, 3]
            gray = np.clip((0.299 * r + 0.587 * g + 0.114 * b) * 0.60 + 102.0, 72.0, 232.0).astype(np.uint8)
            keep_pink = (batch_index == 3 and idx_c == 1) & (a > 100) & (r >= 145) & ((r - g) >= 30) & (b >= 65)
            for ch_i in range(3):
                arr[:, :, ch_i] = np.where(keep_pink, arr[:, :, ch_i], gray)
            arr[a <= 12] = 0
            cells_out.append(Image.fromarray(arr, "RGBA"))
    if len(cells_out) < 4:
        cells_out = [_render_builtin_dahei_style_anchor(256).convert("RGBA")] * 4
    _render_2x2_white_card(syn, cells_out, guide_out)
    return True


def _build_fine_batch_prompt(
    batch_index: int, cat_name: str, trait: str, asymmetric: bool, anchor_from_b1: bool,
    has_style_image: bool, style_text: str, lang: str = "zh", bg_green: bool = False,
) -> str:
    spec, cname, t_clean, s_clean = _FINE_BATCHES[batch_index], ((cat_name or "我家猫咪").strip() or "我家猫咪"), (trait or "").strip(), (style_text or "").strip()
    if lang == "en":
        if batch_index > 1 and anchor_from_b1:
            head = [
                f"Generate ONE 1:1 square 2×2 four-quadrant cartoon sprite batch (Batch {batch_index}/3) for '{cname}' on pure flat #00FF00 chroma-key green.",
                "- STRICT CHARACTER LOCK (HIGHEST PRIORITY): Image #1 is the finalized Batch 1 cartoon sheet of this EXACT cat — lock 100% of Image #1's art style, lineart thickness, chibi head-to-body ratio, facial spots, left/right asymmetric markings, paw socks, tail, and eye color (100% the SAME cat!).",
                "- Image #2 is ONLY the monochrome 2×2 pose guide for the 4 target actions — NEVER copy Image #2's gray shading or colors!",
            ]
        elif has_style_image:
            head = [
                f"Generate ONE 1:1 square 2×2 four-quadrant cartoon sprite batch (Batch {batch_index}/3) for '{cname}' on pure flat #00FF00 chroma-key green.",
                f"- Image #1 is ONLY the art style benchmark (match lineart, shading, and chibi ratio — NEVER copy Image #1's fur colors!).{(' Blend with style mood ' + repr(s_clean) + '.') if s_clean else ''}",
                f"- Image #2 shows the real cat '{cname}' — faithfully reproduce 100% of its coat colors, spots, left/right markings, eyes, nose, paws, and tail.",
            ]
        else:
            ts = s_clean or "cute 2D hand-illustrated cartoon desktop-pet style"
            head = [f"Generate ONE 1:1 square 2×2 four-quadrant cartoon sprite batch (Batch {batch_index}/3) in '{ts}' style on pure flat #00FF00 chroma-key green, reproducing 100% of Image #1 ('{cname}') markings, eyes, paws, and tail."]
        return "\n".join(x for x in [
            *head, (f"- User Priority Visual Details (MUST NOT MISS): {t_clean}." if t_clean else ""),
            (PHOTO_DETAIL_AUDIT_EN if asymmetric else "- Keep markings and proportions consistent across all 4 quadrants."),
            COMMON_SHEET_RULES_EN, f"- 2×2 Quadrant Poses for Batch {batch_index}/3 ({spec['title']}):",
            *[f"  {i + 1}. {lbl}: {spec['poses'][i][4]}" for i, lbl in enumerate(("Top-Left", "Top-Right", "Bottom-Left", "Bottom-Right"))],
            "- Strict Quadrant Spatial Budget: Top row y < 46%, Bottom row y > 54%, Left col x < 46%, Right col x > 54% with >= 12% clean empty gutters.",
        ] if x)
    bg_desc = "纯绿幕底 `#00FF00` 或纯白底 `#FFFFFF`" if bg_green else "纯白干净背景 `#FFFFFF`（或纯绿幕 `#00FF00`）"
    if batch_index > 1 and anchor_from_b1:
        h_zh = [
            f"请严格锁定图 1（`01-character-lock.png`，第 1 组已定稿的「{cname}」卡通猫）的画风、线条粗细、头身比、脸部斑点、左右花纹与瞳色，100% 保持同一只猫，动作姿势参照图 2（`02-pose-guide.png`），绘制「全套精绘 · 第 {batch_index}/3 组：{spec['title']}」四格图：",
            "- 角色锁定（最高优先级）：严禁改变图 1 已定稿猫咪的画风笔触、头身比例、左右不对称斑块、四爪白袜高度与尾巴特征；图 2 仅作本组 4 个动作姿势参考，绝不要照抄图 2 的灰调配色！",
        ]
    elif has_style_image:
        h_zh = [
            f"请参照图 1（`1-画风参考.png`）的画风与头身比例，{('并融入「' + s_clean + '」的画风质感，') if s_clean else ''}把图 2（`2-我家猫咪参考.png`）中的「{cname}」绘制成「全套精绘 · 第 {batch_index}/3 组：{spec['title']}」四格设定图：",
            "- 参考分工：图 1 仅作画风与头身比基准（绝不照抄图 1 毛色）；100% 忠实还原图 2 猫咪的真实毛色花纹、瞳色、鼻头、四爪与尾巴。",
        ]
    else:
        h_zh = [f"请参考图 1（`1-我家猫咪参考.png`），按「{s_clean or '清新可爱的 2D 手绘卡通插画风'}」画风为「{cname}」绘制「全套精绘 · 第 {batch_index}/3 组：{spec['title']}」四格设定图："]
    return "\n".join(x for x in [
        *h_zh, (f"- 用户重点强调的外貌细节（最高优先级，绝不可漏）：{t_clean}。" if t_clean else ""),
        (f"- {PHOTO_DETAIL_AUDIT_ZH}" if asymmetric else "- 跨格一致性：四格不同姿势间花纹比例、配色与头身比保持高度一致。"),
        f"- 第 {batch_index}/3 组（{spec['title']}）2×2 四宫格姿势（1:1 正方形画布，{bg_desc}，零分割线、零文字水印、零阴影，四格留足 `>=12%` 空白间距）：",
        *[f"  {i + 1}. **{p[0]}**：{p[3]}；" for i, p in enumerate(spec["poses"])],
        "- 输出要求：请直接输出高清完整的单张 1:1 `2×2` 四宫格大图，不要拆成多张碎图。",
    ] if x)


def _extract_fine_batch_4poses(syn: SynthBridge, keyed: Image.Image) -> Tuple[str, List[Image.Image]]:
    split_tier, quad_items = split_stylized_quad_2x2(syn, keyed, require_strict_quad=True)
    slots: List[Optional[Image.Image]] = [None, None, None, None]
    for it in quad_items:
        idx = {"front": 0, "side": 1, "sleep": 2, "hold": 3}.get(str(it.get("anchorKey") or ""))
        if idx is not None and slots[idx] is None:
            slots[idx] = it["image"]
    if any(s is None for s in slots):
        fg = np.array(keyed.convert("RGBA"), dtype=np.uint8)[:, :, 3] > 16
        h, w = fg.shape
        gy, _, _ = find_clean_valley(fg.sum(axis=1), int(h * 0.32), int(h * 0.68), min_side_area=40)
        gx_t, _, _ = find_clean_valley(fg[:gy, :].sum(axis=0), int(w * 0.30), int(w * 0.70), min_side_area=30)
        gx_b, _, _ = find_clean_valley(fg[gy:, :].sum(axis=0), int(w * 0.30), int(w * 0.70), min_side_area=30)
        for i, box in enumerate([(0, 0, gx_t, gy), (gx_t, 0, w, gy), (0, gy, gx_b, h), (gx_b, gy, w, h)]):
            if slots[i] is None:
                c_im = keyed.crop(box)
                slots[i] = pad_clean_single(syn, c_im if syn._has_visible_foreground(c_im, min_pixels=24) else keyed)
        split_tier = "valley_quad_fallback" if split_tier == "none" else split_tier
    return split_tier, [s if s is not None else pad_clean_single(syn, keyed) for s in slots]


def _synthesize_fine_batches_atlas(syn: SynthBridge, batches_map: Dict[int, List[Image.Image]]) -> Image.Image:
    b1, b2, b3, mod = batches_map.get(1), batches_map.get(2), batches_map.get(3), syn.mod
    front_cell = syn.normalize_view_cell(b1[0] if b1 else (b2[0] if b2 else next(iter(batches_map.values()))[0]))
    side_r, side_l = (syn.normalize_view_cell(b1[2]) if b1 else front_cell), (syn.normalize_view_cell(b1[3]) if b1 else None)
    if mod is not None and hasattr(mod, "_synthesize_8x11_atlas"):
        atlas, _ = mod._synthesize_8x11_atlas(
            front_cell, side_r, front_cell, has_real_side=bool(b1), has_real_back=False,
            side_left_cell=side_l, has_left_side=bool(b1), has_right_side=bool(b1),
            sleep_cell=(b3[0] if b3 else None), hold_cell=(b2[2] if b2 else None),
        )
    else:
        atlas = Image.new("RGBA", (ATLAS_W, ATLAS_H), (0, 0, 0, 0))
        for ri in range(ATLAS_ROWS):
            for ci in range(ATLAS_COLS):
                atlas.alpha_composite(front_cell, (ci * CELL_W, ri * CELL_H))

    def _put(ri: int, ci: int, tile: Image.Image) -> None:
        atlas.paste((0, 0, 0, 0), (ci * CELL_W, ri * CELL_H, (ci + 1) * CELL_W, (ri + 1) * CELL_H))
        atlas.alpha_composite(tile, (ci * CELL_W, ri * CELL_H))

    def _lock_head(sp: Image.Image, frac: float = 0.55) -> Image.Image:
        nc = syn.normalize_view_cell(sp)
        if mod is not None and hasattr(mod, "_composite_lower_body_lock"):
            try:
                return mod._composite_lower_body_lock(front_cell, nc, split_frac=frac, band_half=9)
            except Exception:
                pass
        return nc

    if b1:
        bc = _lock_head(b1[1], 0.56)
        for ci, t in enumerate([front_cell, syn._articulate_cell(front_cell, 0.4), syn._articulate_cell(bc, 0.3), bc, syn._articulate_cell(bc, -0.2), syn._articulate_cell(front_cell, 0.2)]):
            _put(0, ci, t)
    if b2:
        wc = syn.normalize_view_cell(b2[0])
        for ci, t in enumerate([front_cell, syn._articulate_cell(wc, -1.4), syn._articulate_cell(wc, 1.8), wc]):
            _put(3, ci, t)
        jt = syn._crop_tight(b2[1])
        jb = mod.normalize_view_cell(jt, target_h=156.0, max_w=160.0, bottom_excl=200) if (mod and hasattr(mod, "normalize_view_cell")) else syn.normalize_view_cell(jt)
        for ci, (ang, sx, sy, dy) in enumerate([(0.0, 1.08, 0.86, 0.0), (-2.0, 0.92, 1.08, -12.0), (0.0, 0.98, 0.98, -24.0), (2.0, 0.94, 1.05, -10.0), (0.0, 1.06, 0.88, 0.0)]):
            _put(4, ci, mod._articulate_cell(jb, angle_deg=ang, sx=sx, sy=sy, dy=dy, bottom_excl=200) if (mod and hasattr(mod, "_articulate_cell")) else jb)
        tc_base, q_bub = _lock_head(b2[3], 0.53), (mod._load_or_draw_question_bubble() if (mod and hasattr(mod, "_load_or_draw_question_bubble")) else None)
        for ci, ang in enumerate([0.0, -2.5, -5.0, -7.5, -9.5, -6.5, -3.5, -1.5]):
            tc = front_cell.copy() if ci == 0 else syn._articulate_cell(tc_base, angle_deg=ang, head_dx=ang * 0.16)
            if ci in (3, 4, 7) and q_bub is not None and hasattr(mod, "_overlay_bubble_smart") and not (hasattr(mod, "_has_upper_right_bubble") and mod._has_upper_right_bubble(tc)):
                tc = mod._overlay_bubble_smart(tc, q_bub, prefer_xy=(135, 12), x_range=(126, 143), y_range=(6, 24))
            _put(5, ci, tc)
    if b3:
        yc_base = syn.normalize_view_cell(b3[1])
        ya = np.array(yc_base, dtype=np.int32)
        has_pink = int(((ya[:, :, 3] > 32) & (ya[:, :, 0] >= 145) & ((ya[:, :, 0] - ya[:, :, 1]) >= 32) & (ya[:, :, 2] >= 70)).sum()) >= 40
        for ci, ang in enumerate([-1.8, -3.6, -2.0, 1.2, 2.4, -0.6]):
            yc = syn._articulate_cell(yc_base, angle_deg=ang)
            if not has_pink and mod and hasattr(mod, "_draw_mini_yarn_orb"):
                yc.alpha_composite(mod._draw_mini_yarn_orb(ci * 45.0), (24 + (ci % 3) * 3, 173 - (ci % 2) * 2))
            _put(7, ci, yc)
        rc, gc = _lock_head(b3[2], 0.56), _lock_head(b3[3], 0.53)
        for ci, ang in enumerate([0.0, 1.2, 2.0, 1.0, -1.0, -0.4]):
            _put(8, ci, syn._articulate_cell(rc, angle_deg=ang))
        for ri, ci, ang in [(9, 0, 0.0), (9, 1, 2.0), (9, 2, 3.8), (10, 6, -3.5), (10, 7, -1.8)]:
            _put(ri, ci, syn._articulate_cell(gc, angle_deg=ang, head_dx=ang * 0.4))
    return atlas


def _ingest_fine_batch(
    syn: SynthBridge, session_dir: Path, session_id: str, batch_index: int,
    raw_rgba: Image.Image, orig_path: Optional[Path], source_mode: str, elapsed_ms: int, asymmetric: bool,
) -> Dict[str, Any]:
    keyed = matte_image_auto(syn, raw_rgba, orig_path=orig_path, keep_yellow_butterfly=True)
    if not syn._has_visible_foreground(keyed, min_pixels=48):
        raise PipelineError("EMPTY_IMAGE", "图像去背后没有检测到有效卡通角色。")
    split_tier, poses4 = _extract_fine_batch_4poses(syn, keyed)
    batches_root, b_dir = session_dir / "batches", session_dir / "batches" / f"batch_{batch_index}"
    b_dir.mkdir(parents=True, exist_ok=True)
    pose_files = [str((b_dir / f"pose_{i}.png").resolve()) for i in range(4)]
    for i, pim in enumerate(poses4):
        atomic_save_image(pim, b_dir / f"pose_{i}.png", fmt="PNG")
    if batch_index == 1:
        _render_2x2_white_card(syn, poses4, session_dir / "batch_1_raw.png")
    atomic_write_json(batches_root / f"batch_{batch_index}.json", {"batchIndex": batch_index, "title": _FINE_BATCHES[batch_index]["title"], "splitTier": split_tier, "poses": pose_files, "updatedAt": int(time.time())})

    batches_map, all_previews, batch_previews = {}, [], {}
    for bi in (1, 2, 3):
        d_i = batches_root / f"batch_{bi}"
        if all((d_i / f"pose_{k}.png").is_file() for k in range(4)):
            imgs_i, prev_i = [], []
            for k in range(4):
                p_k = d_i / f"pose_{k}.png"
                with Image.open(p_k) as oim:
                    oim.load()
                    cp_im = oim.convert("RGBA")
                imgs_i.append(cp_im)
                _, p_key, p_lbl, _, _ = _FINE_BATCHES[bi]["poses"][k]
                du = image_to_data_url(cp_im, max_dim=320)
                all_previews.append({"key": f"b{bi}_{p_key}", "label": p_lbl, "path": str(p_k.resolve()), "dataUrl": du})
                prev_i.append({"key": f"b{bi}_{p_key}", "label": p_lbl, "dataUrl": du})
            batches_map[bi], batch_previews[str(bi)] = imgs_i, prev_i

    completed, atlas_8x11, b_ref = sorted(batches_map.keys()), _synthesize_fine_batches_atlas(syn, batches_map), (batches_map.get(1) or poses4)
    anchor_items = [
        {"image": b_ref[0], "name": "stylized_front.png", "roleHint": "front", "anchorKey": "front"},
        {"image": b_ref[2], "name": "stylized_side.png", "roleHint": "right_side", "anchorKey": "side"},
        *([{"image": batches_map[3][0], "name": "stylized_sleep.png", "roleHint": "action", "anchorKey": "sleep"}] if 3 in batches_map else []),
        *([{"image": batches_map[2][2], "name": "stylized_hold.png", "roleHint": "action", "anchorKey": "hold"}] if 2 in batches_map else []),
    ]
    return persist_cartoon_session(
        session_dir=session_dir, session_id=session_id, detected_kind="sheet-8x11",
        raw_sheet_im=raw_rgba, keyed_sheet_im=atlas_8x11, anchor_items=anchor_items, preview_items_override=all_previews,
        summary={"mode": "full", "source": source_mode, "splitTier": split_tier, "elapsedMs": elapsed_ms, "batchIndex": batch_index, "batchTotal": 3, "completedBatches": completed, "asymmetric": asymmetric},
        extra_fields={"mode": "full", "layout": "codex-v2-8x11", "cols": 8, "rows": 11, "batchIndex": batch_index, "batchTotal": 3, "completedBatches": completed, "batchPreviews": batch_previews},
    )


def action_prepare_bundle(config: Dict[str, Any], syn: SynthBridge) -> Dict[str, Any]:
    client_id = str(cfg_get(config, "clientId", "client_id", default="workbuddy") or "workbuddy").strip().lower()
    cat_name = str(cfg_get(config, "catName", "cat_name", default="我家猫咪") or "我家猫咪").strip()
    trait, custom_prompt = str(cfg_get(config, "trait", default="") or "").strip(), str(cfg_get(config, "customPrompt", "custom_prompt", default="") or "").strip()
    asymmetric, reveal_req = bool(cfg_get(config, "asymmetric", default=False)), bool(cfg_get(config, "revealInFinder", "reveal_in_finder", default=False))
    _mode, batch_index, batch_total = _parse_fine_batch_req(config)
    b_raw = str(cfg_get(config, "bundle_dir", "bundleDir", default="") or "").strip()
    bundle_dir = Path(b_raw).expanduser().resolve() if b_raw else (Path.home() / ".meow-pet" / "bundles" / f"{sanitize_slug(cat_name, 'cat')}-{uuid.uuid4().hex[:8]}").resolve()
    bundle_dir.mkdir(parents=True, exist_ok=True)
    s_raw = cfg_get(config, "styleRef", "style_ref", default={})
    style_text = str((s_raw.get("styleText") or s_raw.get("style_text") if isinstance(s_raw, dict) else "") or cfg_get(config, "styleText", "style_text", default="") or "").strip()

    session_id, anchor_from_b1, style_out = "", False, None
    if batch_total == 3:
        session_id, session_dir = _resolve_cartoon_session(config)
        if batch_index in (2, 3) and _export_fine_lock_and_guide(config, syn, session_dir, batch_index, bundle_dir / "01-character-lock.png", bundle_dir / "02-pose-guide.png"):
            anchor_from_b1, has_style_image, style_out, subj_out, prompt_out = True, True, bundle_dir / "01-character-lock.png", bundle_dir / "02-pose-guide.png", bundle_dir / "3-发送指令.txt"
    if not anchor_from_b1:
        src_style_im, style_type, _ = _locate_style_source(config)
        has_style_image, subject_items = (style_type != "none"), _load_subject_inputs(config)
        style_out = export_style_reference_png(syn, src_style_im, style_type, bundle_dir / "1-画风参考.png") if has_style_image else None
        subj_out, prompt_out = bundle_dir / ("2-我家猫咪参考.png" if has_style_image else "1-我家猫咪参考.png"), bundle_dir / ("3-发送指令.txt" if has_style_image else "2-发送指令.txt")
        build_subject_reference_sheet(subject_items, subj_out)

    final_prompt = custom_prompt or (_build_fine_batch_prompt(batch_index, cat_name, trait, asymmetric, anchor_from_b1, has_style_image, style_text) if batch_total == 3 else build_chinese_cartoon_bundle_prompt(client_id, cat_name, trait, asymmetric, has_style_image, style_text))
    atomic_write_text(prompt_out, final_prompt + "\n")
    revealed = False
    if reveal_req and bool(cfg_get(config, "execute_reveal", "executeReveal", default=False)) and sys.platform == "darwin":
        try:
            subprocess.Popen(["open", "-R", *([str(style_out), str(subj_out)] if style_out else [str(subj_out)])], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            revealed = True
        except Exception:
            revealed = False
    res: Dict[str, Any] = {
        "ok": True, "bundleDir": str(bundle_dir), "hasStyleImage": has_style_image,
        "styleImagePath": str(style_out) if style_out else "", "subjectImagePath": str(subj_out), "promptFilePath": str(prompt_out),
        "stylePreviewDataUrl": file_to_preview_data_url(style_out, max_dim=480) if style_out else "",
        "subjectPreviewDataUrl": file_to_preview_data_url(subj_out, max_dim=560), "prompt": final_prompt, "revealed": revealed,
    }
    if batch_total == 3:
        res.update({"sessionId": session_id, "batchIndex": batch_index, "batchTotal": 3, "anchorFromBatch1": anchor_from_b1})
    return res


def action_generate_cartoon(config: Dict[str, Any], syn: SynthBridge) -> Dict[str, Any]:
    start_ms = int(time.time() * 1000)
    provider = str(cfg_get(config, "provider", default="agy") or "agy").strip().lower()
    provider = "agy" if provider == "antigravity" else ("openai-compatible" if provider in ("openai", "api") else provider)
    if provider not in ("agy", "gemini", "openai-compatible"):
        raise PipelineError("INVALID_PROVIDER", f"不支持的生成引擎：{provider}（可选 agy / gemini / openai-compatible）。")

    mode, batch_index, batch_total = _parse_fine_batch_req(config)
    cat_name = str(cfg_get(config, "catName", "cat_name", "variantName", "variant_name", default="猫咪") or "猫咪").strip()
    trait, custom_prompt = str(cfg_get(config, "trait", default="") or "").strip(), str(cfg_get(config, "customPrompt", "custom_prompt", default="") or "").strip()
    asymmetric = bool(cfg_get(config, "asymmetric", default=(batch_total == 3)))
    api_key, base_url, model_name = str(cfg_get(config, "apiKey", "api_key", default="") or "").strip(), str(cfg_get(config, "baseUrl", "base_url", default="") or "").strip(), str(cfg_get(config, "model", default="") or "").strip()
    concurrency = int(cfg_get(config, "concurrency", default=os.environ.get("MEOWPET_AI_CONCURRENCY", 5)) or 5)
    session_id, session_dir = _resolve_cartoon_session(config)
    s_raw = cfg_get(config, "styleRef", "style_ref", default={})
    style_text = str((s_raw.get("styleText") or s_raw.get("style_text") if isinstance(s_raw, dict) else "") or cfg_get(config, "styleText", "style_text", default="") or "").strip()

    stage_root = Path(cfg_get(config, "stage_root", "stageRoot", default=str(Path.home() / ".meow-pet" / "cache"))).expanduser()
    stage_root.mkdir(parents=True, exist_ok=True)
    stage_dir = Path(tempfile.mkdtemp(prefix="ai-pack-", dir=str(stage_root)))

    if batch_total == 3:
        try:
            lock_p, guide_p, out_raw_p = stage_dir / "01-character-lock.png", stage_dir / "02-pose-guide.png", stage_dir / f"fine_batch_{batch_index}.png"
            anchored = batch_index in (2, 3) and _export_fine_lock_and_guide(config, syn, session_dir, batch_index, lock_p, guide_p)
            if anchored:
                ref_paths, has_style_im = [lock_p, guide_p], True
            else:
                src_st, st_type, _ = _locate_style_source(config)
                has_style_im, subj_p = (st_type != "none"), build_subject_reference_sheet(_load_subject_inputs(config), stage_dir / "subject_reference_sheet.png")
                ref_paths = [export_style_reference_png(syn, src_st, st_type, stage_dir / "style_reference.png"), subj_p] if has_style_im else [subj_p]
            if provider == "agy":
                agy_bin = resolve_agy_binary(str(cfg_get(config, "agy_bin", "agyPath", default="") or ""))
                if not agy_bin:
                    raise PipelineError("MODEL_UNAVAILABLE", "未找到本机 Antigravity 命令（agy），请安装登录或切换至外部画图工具。")
                img_strs, spec = [str(p) for p in ref_paths], _FINE_BATCHES[batch_index]
                descs = [
                    f"- Image #1 (`{ref_paths[0]}`) is the **STRICT Finalized Batch 1 Character Lock** — keep 100% identical art style, chibi ratio, spots, L/R asymmetric markings, paw socks, and eye color!",
                    f"- Image #2 (`{ref_paths[1]}`) is ONLY the **monochrome 2×2 Pose Guide** for the 4 actions — NEVER copy Image #2's gray color!",
                ] if anchored else [f"- Image #{i + 1} (`{p}`): {'Art Style Benchmark ONLY (do NOT copy coat colors)' if (has_style_im and i == 0) else ('Real Cat Photo Reference for ' + cat_name)}" for i, p in enumerate(ref_paths)]
                agy_prompt = build_agy_single_call_prompt(
                    role_title=f"2x2 cartoon sprite batch {batch_index}/3 ({spec['title']})",
                    image_paths=img_strs, image_name=f"stylized_fine_batch_{batch_index}_2x2", image_descriptions=descs,
                    layout_instruction="`1:1` square **`2×2` four-quadrant sprite batch** on pure flat `#00FF00` chroma-key green",
                    frame_instructions=[
                        PHOTO_DETAIL_AUDIT_EN if asymmetric else "- Keep markings consistent across all 4 poses.",
                        *([f"- User Priority Visual Details: {trait}."] if trait else []),
                        *[f"- **{p[0]} ({p[1]})**: {p[4]}" for p in spec["poses"]],
                        "- **Strict Quadrant Spatial Budget**: Top row `y < 46%`, Bottom row `y > 54%`, Left col `x < 46%`, Right col `x > 54%`, keeping `>= 12%` clean `#00FF00` gutters!",
                    ],
                    extra_note=custom_prompt,
                )
                shutil.copyfile(run_agy_sheet_job(agy_bin=agy_bin, stage_dir=stage_dir, prompt=agy_prompt, ignored_paths=img_strs, timeout_s=240, retries=1), out_raw_p)
            else:
                api_prompt = custom_prompt or _build_fine_batch_prompt(batch_index, cat_name, trait, asymmetric, anchored, has_style_im, style_text, lang="en", bg_green=True)
                fn_api = call_gemini_image_api if provider == "gemini" else call_openai_compatible_image_api
                atomic_write_bytes(out_raw_p, fn_api(api_key=api_key, prompt=api_prompt, image_paths=ref_paths, base_url=base_url, model=model_name, timeout_s=120))
            with Image.open(out_raw_p) as oim:
                oim.load()
                raw_b_im = oim.convert("RGBA")
            return _ingest_fine_batch(syn, session_dir, session_id, batch_index, raw_b_im, out_raw_p, provider, int(time.time() * 1000) - start_ms, asymmetric)
        finally:
            shutil.rmtree(stage_dir, ignore_errors=True)

    subject_items = _load_subject_inputs(config)
    src_style_im, style_type, detected_style_atlas = _locate_style_source(config)
    has_style_image = style_type != "none"

    try:
        staged_style: Optional[Path] = export_style_reference_png(syn, src_style_im, style_type, stage_dir / "style_reference.png") if has_style_image else None
        subject_sheet = build_subject_reference_sheet(subject_items, stage_dir / "subject_reference_sheet.png")

        stage_a_start = int(time.time() * 1000)
        raw_stage_a_path = stage_dir / "stage_a_output.png"

        if provider == "agy":
            agy_bin = resolve_agy_binary(str(cfg_get(config, "agy_bin", "agyPath", default="") or ""))
            if not agy_bin:
                raise PipelineError("MODEL_UNAVAILABLE", "未找到本机 Antigravity 命令（agy），请安装登录或切换至外部画图工具。")
            trait_clause = f" Additional traits: {trait}." if trait else ""
            asym_clause = " Preserve true left/right asymmetric markings without mirroring." if asymmetric else ""
            if has_style_image and staged_style is not None:
                stage_a_imgs = [str(staged_style), str(subject_sheet)]
                style_blend = f" Also emphasize this requested style mood: '{style_text}'." if style_text else ""
                stage_a_descs = [
                    f"- Image #1 (`{staged_style}`) is the **Art Style Benchmark** (match this exact lineart weight, shading texture, cute chibi proportions, and expressive facial style — NEVER copy Image #1's fur markings/colors!).{style_blend}",
                    f"- Image #2 (`{subject_sheet}`) is the **Real Subject Reference ({len(subject_items)} view(s) for {cat_name})** (faithfully capture 100% of this character's exact species, coat colors, stripes/patches, ear shape, eye color, nose, paws, and tail!{trait_clause}{asym_clause})",
                ]
            else:
                stage_a_imgs = [str(subject_sheet)]
                target_style = style_text or "cute 2D hand-illustrated cartoon desktop-pet style"
                stage_a_descs = [
                    f"- Image #1 (`{subject_sheet}`) is the **Real Subject Reference ({len(subject_items)} view(s) for {cat_name})** — redraw this character strictly into the **'{target_style}'** artistic style (NO raw photo cutouts!) while faithfully capturing 100% of this character's exact coat colors, stripes/patches, ear shape, eye color, nose, paws, and tail!{trait_clause}{asym_clause}",
                ]
            stage_a_prompt = build_agy_single_call_prompt(
                role_title="2x2 character identity & style anchor sheet",
                image_paths=stage_a_imgs,
                image_name="stylized_identity_anchor_2x2",
                image_descriptions=stage_a_descs,
                layout_instruction="`1:1` square **`2×2` four-quadrant character identity anchor grid** on pure flat `#00FF00` chroma-key green",
                frame_instructions=[
                    PHOTO_DETAIL_AUDIT_EN,
                    "- **Top-Left quadrant (FRONT SEATED)**: Canonical front-facing upright seated character looking straight at the viewer, BOTH front paws neatly planted together on the ground, tail curled calmly low on viewer-RIGHT, expressive open eyes.",
                    "- **Top-Right quadrant (SIDE RUNNING PROFILE)**: Right-facing (`+X`) energetic full-body side profile trotting/running stride, full head, torso, four legs, and tail cleanly inside top-right quadrant.",
                    "- **Bottom-Left quadrant (COZY CURLED SLEEP)**: Character curled up compactly and peacefully sleeping/loafing low on the ground (`wide low oval silhouette`), eyes gently closed in restful sleep (NOT sitting upright, NOT a back view!).",
                    "- **Bottom-Right quadrant (SLIM VERTICAL SCRUFF-HOLD)**: Character floating in an **ultra-slim narrow elongated vertical dangling strip** as if lifted invisibly by the back of the neck scruff (ears/head at top facing forward, narrow vertical torso, front and hind legs dangling straight down limply in a tall thin vertical silhouette; NOT sitting, NOT waving; **ABSOLUTELY NO human hand, NO fingers, NO arm, NO collar, NO leash — invisible lift only!**).",
                    "- **Strict Quadrant Spatial Budget**: ALL 4 poses MUST fit strictly inside their own quadrant (`Top row: y < 46%`, `Bottom row: y > 54%`, `Left col: x < 46%`, `Right col: x > 54%`), keeping an unbroken empty `#00FF00` cross-gutter `>= 12%` across `46%..54%`!",
                ],
                extra_note=custom_prompt,
            )
            found_a = run_agy_sheet_job(
                agy_bin=agy_bin,
                stage_dir=stage_dir,
                prompt=stage_a_prompt,
                ignored_paths=stage_a_imgs,
                timeout_s=240,
                retries=1,
            )
            shutil.copyfile(found_a, raw_stage_a_path)
        else:
            api_imgs = [staged_style, subject_sheet] if (has_style_image and staged_style is not None) else [subject_sheet]
            api_prompt = build_api_multimodal_stage_a_prompt(
                cat_name=cat_name,
                trait=trait,
                custom_prompt=custom_prompt,
                asymmetric=asymmetric,
                has_style_image=has_style_image,
                style_text=style_text,
            )
            if provider == "gemini":
                img_bytes = call_gemini_image_api(
                    api_key=api_key,
                    prompt=api_prompt,
                    image_paths=api_imgs,
                    base_url=base_url,
                    model=model_name,
                    timeout_s=120,
                )
            else:
                img_bytes = call_openai_compatible_image_api(
                    api_key=api_key,
                    prompt=api_prompt,
                    image_paths=api_imgs,
                    base_url=base_url,
                    model=model_name,
                    timeout_s=120,
                )
            atomic_write_bytes(raw_stage_a_path, img_bytes)

        stage_a_ms = int(time.time() * 1000) - stage_a_start

        with Image.open(raw_stage_a_path) as raw_im_open:
            raw_im_open.load()
            raw_stage_a_im = raw_im_open.convert("RGBA")

        keyed_stage_a = matte_image_auto(syn, raw_stage_a_im, orig_path=raw_stage_a_path, keep_yellow_butterfly=False)
        split_tier, anchor_items = split_stylized_quad_2x2(syn, keyed_stage_a, require_strict_quad=False)
        detected_kind = "quad-2x2" if len(anchor_items) >= 2 else "single"

        # Save Stage A anchors into stage_dir for optional Stage B conditioning
        stage_anchors_dir = stage_dir / "anchors"
        stage_anchors_dir.mkdir(parents=True, exist_ok=True)
        anchor_paths_by_key: Dict[str, Path] = {}
        for item in anchor_items:
            ak = str(item.get("anchorKey") or "")
            if ak and ak not in anchor_paths_by_key:
                ap = stage_anchors_dir / f"{ak}.png"
                atomic_save_image(item["image"], ap, fmt="PNG")
                anchor_paths_by_key[ak] = ap
        if "front" not in anchor_paths_by_key and anchor_items:
            ap = stage_anchors_dir / "front.png"
            atomic_save_image(anchor_items[0]["image"], ap, fmt="PNG")
            anchor_paths_by_key["front"] = ap

        extra_ai_sheets: Dict[str, Dict[str, Any]] = {}
        succeeded_sheets: List[str] = []
        failed_sheets: List[Dict[str, str]] = []
        stage_b_start = int(time.time() * 1000)

        if mode == "full" and "front" in anchor_paths_by_key:
            refs_dir = stage_dir / "refs"
            refs = prepare_stage_b_references(
                syn=syn,
                front_path=anchor_paths_by_key["front"],
                side_path=anchor_paths_by_key.get("side"),
                sleep_path=anchor_paths_by_key.get("sleep"),
                hold_path=anchor_paths_by_key.get("hold"),
                style_atlas_path=detected_style_atlas,
                refs_dir=refs_dir,
            )
            jobs = _build_stage_b_job_definitions(
                refs=refs,
                front_anchor_path=anchor_paths_by_key["front"],
                subject_sheet_path=subject_sheet,
                asymmetric=asymmetric,
            )
            max_workers = max(1, min(6, concurrency, len(jobs)))

            def _run_one_stage_b(job: Dict[str, Any]) -> Tuple[str, Optional[Dict[str, Any]], Optional[Dict[str, str]]]:
                jkey = str(job["key"])
                job_dir = stage_dir / f"job_{jkey}"
                job_dir.mkdir(parents=True, exist_ok=True)
                j_start = int(time.time() * 1000)
                try:
                    if provider == "agy":
                        out_p = run_agy_sheet_job(
                            agy_bin=agy_bin,
                            stage_dir=job_dir,
                            prompt=job["prompt"],
                            ignored_paths=job["imagePaths"],
                            extra_dirs=[stage_dir],
                            timeout_s=180,
                            retries=2,
                        )
                        data_b = out_p.read_bytes()
                        ext = out_p.suffix.lower() or ".png"
                    elif provider == "gemini":
                        data_b = call_gemini_image_api(
                            api_key=api_key,
                            prompt=job["prompt"],
                            image_paths=[Path(p) for p in job["imagePaths"]],
                            base_url=base_url,
                            model=model_name,
                            timeout_s=120,
                        )
                        ext = ".png"
                    else:
                        data_b = call_openai_compatible_image_api(
                            api_key=api_key,
                            prompt=job["prompt"],
                            image_paths=[Path(p) for p in job["imagePaths"]],
                            base_url=base_url,
                            model=model_name,
                            timeout_s=120,
                        )
                        ext = ".png"
                    return (
                        jkey,
                        {
                            "bytes": data_b,
                            "ext": ext,
                            "cols": job["cols"],
                            "rows": job["rows"],
                            "elapsedMs": int(time.time() * 1000) - j_start,
                        },
                        None,
                    )
                except Exception as exc:
                    code = exc.code if isinstance(exc, PipelineError) else "FAILED"
                    log_err(f"Stage B sheet {jkey} degraded gracefully: {exc}")
                    return (jkey, None, {"key": jkey, "code": code, "error": str(exc)})

            with concurrent.futures.ThreadPoolExecutor(max_workers=max_workers) as pool:
                futures = [pool.submit(_run_one_stage_b, jb) for jb in jobs]
                for fut in concurrent.futures.as_completed(futures):
                    jkey, ok_rec, fail_rec = fut.result()
                    if ok_rec is not None:
                        extra_ai_sheets[jkey] = ok_rec
                        succeeded_sheets.append(jkey)
                    elif fail_rec is not None:
                        failed_sheets.append(fail_rec)

        stage_b_ms = int(time.time() * 1000) - stage_b_start
        total_ms = int(time.time() * 1000) - start_ms
        summary = {
            "mode": mode,
            "provider": provider,
            "splitTier": split_tier,
            "elapsedMs": total_ms,
            "stageAMs": stage_a_ms,
            "stageBMs": stage_b_ms,
            "stageBCount": len(succeeded_sheets),
            "succeededSheets": sorted(succeeded_sheets),
            "failedSheets": failed_sheets,
            "asymmetric": asymmetric,
        }
        return persist_cartoon_session(
            session_dir=session_dir,
            session_id=session_id,
            detected_kind=detected_kind,
            raw_sheet_im=raw_stage_a_im,
            keyed_sheet_im=keyed_stage_a,
            anchor_items=anchor_items,
            extra_ai_sheets=extra_ai_sheets,
            summary=summary,
        )
    finally:
        shutil.rmtree(stage_dir, ignore_errors=True)


def action_import_result(config: Dict[str, Any], syn: SynthBridge) -> Dict[str, Any]:
    start_ms = int(time.time() * 1000)
    _mode, batch_index, batch_total = _parse_fine_batch_req(config)
    session_id, session_dir = _resolve_cartoon_session(config)
    asymmetric = bool(cfg_get(config, "asymmetric", default=True))

    img_path_raw = str(cfg_get(config, "image_path", "imagePath", "path", default="") or "").strip()
    img_data_url = str(cfg_get(config, "imageDataUrl", "image_data_url", "dataUrl", "base64", default="") or "").strip()

    orig_path: Optional[Path] = None
    if img_path_raw and os.path.isfile(img_path_raw):
        orig_path = Path(img_path_raw).resolve()
        with Image.open(orig_path) as im:
            im.load()
            raw_im = im.copy()
    elif img_data_url:
        raw_bytes, _ = decode_data_url_or_b64(img_data_url)
        with Image.open(io.BytesIO(raw_bytes)) as im:
            im.load()
            raw_im = im.copy()
    else:
        raise PipelineError("MISSING_IMAGE", "请拖入或上传需要导入的图片。")

    try:
        raw_im = ImageOps.exif_transpose(raw_im)
    except Exception:
        pass
    raw_rgba = raw_im.convert("RGBA")
    if batch_total == 3:
        return _ingest_fine_batch(
            syn=syn, session_dir=session_dir, session_id=session_id, batch_index=batch_index,
            raw_rgba=raw_rgba, orig_path=orig_path, source_mode="import",
            elapsed_ms=int(time.time() * 1000) - start_ms, asymmetric=asymmetric,
        )
    keyed = matte_image_auto(syn, raw_rgba, orig_path=orig_path, keep_yellow_butterfly=True)
    if not syn._has_visible_foreground(keyed, min_pixels=48):
        raise PipelineError("EMPTY_IMAGE", "导入的图片去背后没有检测到有效卡通角色。")

    sheet_kind = detect_sprite_grid_kind(keyed)
    if sheet_kind in ("sheet-8x11", "sheet-4x3"):
        cols, rows = (8, 11) if sheet_kind == "sheet-8x11" else (4, 3)
        cw = keyed.width / float(cols)
        ch = keyed.height / float(rows)
        first_four: List[Image.Image] = []
        for r in range(rows):
            for c in range(cols):
                x0, y0 = int(round(c * cw)), int(round(r * ch))
                x1, y1 = int(round((c + 1) * cw)), int(round((r + 1) * ch))
                cell = keyed.crop((x0, y0, x1, y1))
                if syn._has_visible_foreground(cell, min_pixels=36):
                    first_four.append(pad_clean_single(syn, cell))
                    if len(first_four) >= 4:
                        break
            if len(first_four) >= 4:
                break

        if not first_four:
            first_four = [pad_clean_single(syn, keyed)]

        previews_dir = session_dir / "previews"
        previews_dir.mkdir(parents=True, exist_ok=True)
        previews: List[Dict[str, Any]] = []
        for idx, frame_im in enumerate(first_four[:4]):
            fp = previews_dir / f"preview_frame_{idx + 1}.png"
            atomic_save_image(frame_im, fp, fmt="PNG")
            previews.append({
                "key": f"frame_{idx + 1}",
                "label": f"第 {idx + 1} 帧",
                "path": str(fp.resolve()),
                "dataUrl": image_to_data_url(frame_im, max_dim=360),
            })

        anchor_items = [{
            "image": first_four[0],
            "name": "stylized_front.png",
            "roleHint": "front",
            "anchorKey": "front",
        }]
        elapsed_ms = int(time.time() * 1000) - start_ms
        return persist_cartoon_session(
            session_dir=session_dir,
            session_id=session_id,
            detected_kind=sheet_kind,
            raw_sheet_im=raw_rgba,
            keyed_sheet_im=keyed,
            anchor_items=anchor_items,
            preview_items_override=previews,
            summary={"mode": "import", "elapsedMs": elapsed_ms, "stageBCount": 0},
        )

    # Check if genuine 2x2 4-pose cartoon sheet
    split_tier, quad_items = split_stylized_quad_2x2(syn, keyed, require_strict_quad=True)
    if len(quad_items) >= 3:
        elapsed_ms = int(time.time() * 1000) - start_ms
        return persist_cartoon_session(
            session_dir=session_dir,
            session_id=session_id,
            detected_kind="quad-2x2",
            raw_sheet_im=raw_rgba,
            keyed_sheet_im=keyed,
            anchor_items=quad_items,
            summary={"mode": "import", "splitTier": split_tier, "elapsedMs": elapsed_ms, "stageBCount": 0},
        )

    # Single cartoon cat figure
    single_front = pad_clean_single(syn, keyed)
    elapsed_ms = int(time.time() * 1000) - start_ms
    return persist_cartoon_session(
        session_dir=session_dir,
        session_id=session_id,
        detected_kind="single",
        raw_sheet_im=raw_rgba,
        keyed_sheet_im=single_front,
        anchor_items=[{
            "image": single_front,
            "name": "stylized_front.png",
            "roleHint": "front",
            "anchorKey": "front",
        }],
        summary={"mode": "import", "elapsedMs": elapsed_ms, "stageBCount": 0},
    )


def _resolve_target_sprite_image(config: Dict[str, Any]) -> Tuple[Image.Image, Optional[Path]]:
    candidates = [
        cfg_get(config, "atlas_path", "atlasPath", "sprite_path", "spritePath", "target_png", "targetPng"),
        cfg_get(config, "thumb_path", "thumbPath"),
    ]
    for c in candidates:
        if c and os.path.isfile(str(c)):
            p = Path(str(c)).resolve()
            with Image.open(p) as im:
                im.load()
                return im.copy(), p
    data_url = str(cfg_get(config, "atlasDataUrl", "atlas_data_url", default="") or "").strip()
    if data_url:
        b, _ = decode_data_url_or_b64(data_url)
        with Image.open(io.BytesIO(b)) as im:
            im.load()
            return im.copy(), None
    raise PipelineError("MISSING_ATLAS", "未找到目标角色精灵图，请确认角色文件路径存在。")


def action_prepare_row_bundle(config: Dict[str, Any], syn: SynthBridge) -> Dict[str, Any]:
    row_spec = resolve_row_spec(cfg_get(config, "row"), str(cfg_get(config, "rowCode", "row_code", default="") or ""))
    client_id = str(cfg_get(config, "clientId", "client_id", default="workbuddy") or "workbuddy").strip().lower()
    instruction = str(cfg_get(config, "instruction", default="") or "").strip()
    asymmetric = bool(cfg_get(config, "asymmetric", default=False))
    reveal_requested = bool(cfg_get(config, "revealInFinder", "reveal_in_finder", default=False))

    bundle_dir_raw = str(cfg_get(config, "bundle_dir", "bundleDir", default="") or "").strip()
    if bundle_dir_raw:
        bundle_dir = Path(bundle_dir_raw).expanduser().resolve()
    else:
        bundle_dir = (Path.home() / ".meow-pet" / "row-bundles" / f"{row_spec['code'].lower()}-{uuid.uuid4().hex[:8]}").resolve()
    bundle_dir.mkdir(parents=True, exist_ok=True)

    atlas_im, _atlas_path = _resolve_target_sprite_image(config)
    anchor_out = bundle_dir / "1-猫咪基准图.png"
    export_style_reference_png(syn, atlas_im, "variant", anchor_out)

    ref_out_str = ""
    ref_path_in = str(cfg_get(config, "ref_image_path", "refImagePath", default="") or "").strip()
    ref_data_url = str(cfg_get(config, "refImageDataUrl", "ref_image_data_url", default="") or "").strip()
    if (ref_path_in and os.path.isfile(ref_path_in)) or ref_data_url:
        ref_out = bundle_dir / "2-补充参考.png"
        if ref_path_in and os.path.isfile(ref_path_in):
            with Image.open(ref_path_in) as rim:
                rim.load()
                export_style_reference_png(syn, rim.copy(), "custom", ref_out)
        else:
            rb, _ = decode_data_url_or_b64(ref_data_url)
            with Image.open(io.BytesIO(rb)) as rim:
                rim.load()
                export_style_reference_png(syn, rim.copy(), "custom", ref_out)
        ref_out_str = str(ref_out)

    prompt = build_chinese_row_redraw_prompt(
        row_spec=row_spec,
        client_id=client_id,
        instruction=instruction,
        asymmetric=asymmetric,
        has_ref_image=bool(ref_out_str),
    )
    prompt_out = bundle_dir / "2-重绘指令.txt"
    atomic_write_text(prompt_out, prompt + "\n")

    revealed = False
    if reveal_requested and bool(cfg_get(config, "execute_reveal", "executeReveal", default=False)):
        if sys.platform == "darwin":
            try:
                reveal_args = ["open", "-R", str(anchor_out)]
                if ref_out_str:
                    reveal_args.append(ref_out_str)
                subprocess.Popen(reveal_args, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
                revealed = True
            except Exception:
                revealed = False

    return {
        "ok": True,
        "bundleDir": str(bundle_dir),
        "rowCode": row_spec["code"],
        "row": row_spec["row"],
        "anchorImagePath": str(anchor_out),
        "refImagePath": ref_out_str,
        "guideImagePath": ref_out_str,
        "promptFilePath": str(prompt_out),
        "anchorPreviewDataUrl": file_to_preview_data_url(anchor_out, max_dim=480),
        "prompt": prompt,
        "revealed": revealed,
    }


def action_generate_row(config: Dict[str, Any], syn: SynthBridge) -> Dict[str, Any]:
    row_spec = resolve_row_spec(cfg_get(config, "row"), str(cfg_get(config, "rowCode", "row_code", default="") or ""))
    provider = str(cfg_get(config, "provider", default="agy") or "agy").strip().lower()
    if provider == "antigravity":
        provider = "agy"
    elif provider in ("openai", "api"):
        provider = "openai-compatible"
    if provider not in ("agy", "gemini", "openai-compatible"):
        raise PipelineError("INVALID_PROVIDER", f"不支持的重绘引擎：{provider}。")

    instruction = str(cfg_get(config, "instruction", default="") or "").strip()
    asymmetric = bool(cfg_get(config, "asymmetric", default=False))
    api_key = str(cfg_get(config, "apiKey", "api_key", default="") or "").strip()
    base_url = str(cfg_get(config, "baseUrl", "base_url", default="") or "").strip()
    model_name = str(cfg_get(config, "model", default="") or "").strip()

    row_session_id = str(cfg_get(config, "rowSessionId", "row_session_id", default="") or f"rs-{uuid.uuid4().hex[:12]}").strip()
    row_session_dir_raw = str(cfg_get(config, "row_session_dir", "rowSessionDir", default="") or "").strip()
    if row_session_dir_raw:
        row_session_dir = Path(row_session_dir_raw).expanduser().resolve()
    else:
        row_session_dir = (Path.home() / ".meow-pet" / "row-sessions" / row_session_id).resolve()
    row_session_dir.mkdir(parents=True, exist_ok=True)

    atlas_im, _atlas_path = _resolve_target_sprite_image(config)
    ref_cell: Optional[Image.Image] = None
    if atlas_im.width >= ATLAS_COLS * 64 and atlas_im.height >= ATLAS_ROWS * 64:
        cw_r = atlas_im.width // ATLAS_COLS
        ch_r = atlas_im.height // ATLAS_ROWS
        c0_crop = matte_image_auto(syn, atlas_im.crop((0, 0, cw_r, ch_r)))
        ref_cell = syn._resize_rgba_clean(c0_crop, (CELL_W, CELL_H))

    stage_root = Path(cfg_get(config, "stage_root", "stageRoot", default=str(Path.home() / ".meow-pet" / "cache"))).expanduser()
    stage_root.mkdir(parents=True, exist_ok=True)
    stage_dir = Path(tempfile.mkdtemp(prefix="ai-row-", dir=str(stage_root)))

    try:
        anchor_png = stage_dir / "character_anchor.png"
        export_style_reference_png(syn, atlas_im, "variant", anchor_png)

        ref_image_paths: List[Path] = [anchor_png]
        ref_path_in = str(cfg_get(config, "ref_image_path", "refImagePath", default="") or "").strip()
        ref_data_url = str(cfg_get(config, "refImageDataUrl", "ref_image_data_url", default="") or "").strip()
        if (ref_path_in and os.path.isfile(ref_path_in)) or ref_data_url:
            user_ref_png = stage_dir / "user_reference.png"
            if ref_path_in and os.path.isfile(ref_path_in):
                with Image.open(ref_path_in) as rim:
                    rim.load()
                    export_style_reference_png(syn, rim.copy(), "custom", user_ref_png)
            else:
                rb, _ = decode_data_url_or_b64(ref_data_url)
                with Image.open(io.BytesIO(rb)) as rim:
                    rim.load()
                    export_style_reference_png(syn, rim.copy(), "custom", user_ref_png)
            ref_image_paths.append(user_ref_png)

        row_label = row_spec["code"]
        asym_rule = ""
        if asymmetric:
            if row_spec["row"] == 2 and row_label == "R02":
                asym_rule = (
                    "ASYMMETRIC MARKINGS LOCK (CRITICAL): Render the TRUE left-facing side profile matching "
                    "the Character Anchor anatomy — NEVER horizontally mirror right-side markings!"
                )
            else:
                asym_rule = (
                    "ASYMMETRIC MARKINGS LOCK (CRITICAL): Preserve the exact left-vs-right asymmetric fur patches "
                    "and face markings of the Character Anchor without mirroring."
                )

        raw_row_path = row_session_dir / "raw_row.png"

        if provider == "agy":
            agy_bin = resolve_agy_binary(str(cfg_get(config, "agy_bin", "agyPath", default="") or ""))
            if not agy_bin:
                raise PipelineError("MODEL_UNAVAILABLE", "未找到本机 Antigravity 命令（agy），无法执行模型直出重绘。")
            img_strs = [str(p) for p in ref_image_paths]
            prompt_lines = [
                "You are redrawing ONE sprite animation sheet for an existing 2D desktop-pet character.",
                "Do NOT call `schedule`, `manage_task`, `run_command`, `sips`, Figma MCP tools, or any HTML tools.",
                "",
                f"Character Style & Identity Anchor (MUST keep 100% identical character design, colors, markings, eye color, proportions, and outline): `{anchor_png}`",
                f"Additional User Reference Image: `{ref_image_paths[1]}`" if len(ref_image_paths) > 1 else "",
                f"User Modification Instruction (HIGHEST PRIORITY): {instruction}" if instruction else "",
                asym_rule,
                "",
                f"Target Action Row ({row_label}): {row_spec['desc_en']}",
                f"Required Sheet Layout: `{row_spec['aspect']}` **{row_spec['layout_en']}** on a **100% pure flat `#00FF00` chroma-key green background**.",
                COMMON_SHEET_RULES_EN,
                "",
                "CRITICAL TOOL & SPEED CONSTRAINTS:",
                "- If the built-in `generate_image` tool is directly available in your toolset, call it ONCE; otherwise call `invoke_subagent` on `image-generator` ONCE (NEVER Figma MCP).",
                f'- Pass ONLY {len(img_strs)} path(s) in `ImagePaths`: {json.dumps(img_strs, ensure_ascii=False)} (NEVER > 2) and `ImageName`: "redrawn_{row_label.lower()}".',
                "- Make STRICTLY ONE generation call (accept the first result immediately, NO v2/v3 retries) and do NOT call `read_file` on the generated output.",
                "- NEVER call `schedule`, NEVER call `manage_task`, NEVER call `run_command`/`sips`.",
                "",
                "Steps:",
                f"1. Inspect {' and '.join(f'`{p}`' for p in img_strs)} using `read_file`.",
                f"2. Generate the clean `#00FF00` sprite sheet for {row_label} matching the Character Anchor and User Modification Instruction.",
                "3. If waiting for `image-generator`, end your turn immediately with no `schedule` timer. Once you have the generated image path, reply immediately ONLY with that exact absolute file path.",
            ]
            prompt_str = "\n".join(ln for ln in prompt_lines if ln != "")
            found_p = run_agy_sheet_job(
                agy_bin=agy_bin,
                stage_dir=stage_dir,
                prompt=prompt_str,
                ignored_paths=img_strs,
                expected_out=str(stage_dir / "redrawn_strip.png"),
                timeout_s=240,
                retries=1,
            )
            shutil.copyfile(found_p, raw_row_path)
        else:
            api_prompt = "\n".join(filter(None, [
                f"Redraw ONE sprite animation sheet ({row_label}, {row_spec['count']} frames) for the 2D cartoon desktop-pet character in Image #1.",
                "- Image #1 is the STRICT Character & Art Style Anchor (keep 100% identical character design, colors, markings, eye color, lineart weight, and chibi proportions).",
                "- Image #2 is an additional pose/detail reference from the user." if len(ref_image_paths) > 1 else "",
                f"- User Modification Instruction (HIGHEST PRIORITY): {instruction}" if instruction else "",
                asym_rule,
                f"- Action Specification ({row_label}): {row_spec['desc_en']}",
                f"- Layout: {row_spec['aspect']} {row_spec['layout_en']} on a 100% pure flat solid #00FF00 chroma-key green background.",
                COMMON_SHEET_RULES_EN,
            ]))
            if provider == "gemini":
                img_b = call_gemini_image_api(
                    api_key=api_key,
                    prompt=api_prompt,
                    image_paths=ref_image_paths,
                    base_url=base_url,
                    model=model_name,
                    timeout_s=120,
                )
            else:
                img_b = call_openai_compatible_image_api(
                    api_key=api_key,
                    prompt=api_prompt,
                    image_paths=ref_image_paths,
                    base_url=base_url,
                    model=model_name,
                    timeout_s=120,
                )
            atomic_write_bytes(raw_row_path, img_b)

        with Image.open(raw_row_path) as gen_im:
            gen_im.load()
            raw_frames = extract_row_frames(syn, gen_im, row_spec, orig_path=raw_row_path)

        norm_cells = normalize_row_frames_to_cells(syn, raw_frames, row_spec, ref_cell=ref_cell, cell_size=(CELL_W, CELL_H))
        frames_dir = row_session_dir / "frames"
        frames_dir.mkdir(parents=True, exist_ok=True)
        frame_paths: List[str] = []
        frame_previews: List[str] = []
        for idx, cell_im in enumerate(norm_cells):
            fp = frames_dir / f"frame_{idx:02d}.png"
            atomic_save_image(cell_im, fp, fmt="PNG")
            frame_paths.append(str(fp.resolve()))
            frame_previews.append(image_to_data_url(cell_im))

        strip_im = render_frames_preview_strip(norm_cells)
        strip_path = row_session_dir / "preview_strip.png"
        atomic_save_image(strip_im, strip_path, fmt="PNG")
        preview_data_url = image_to_data_url(strip_im, max_dim=960)

        row_session_doc = {
            "schema": "meowpet-row-session/v1",
            "rowSessionId": row_session_id,
            "rowSessionDir": str(row_session_dir.resolve()),
            "row": row_spec["row"],
            "rowCode": row_label,
            "expectedCount": row_spec["count"],
            "rawImagePath": str(raw_row_path.resolve()),
            "previewStripPath": str(strip_path.resolve()),
            "framePaths": frame_paths,
            "previewDataUrl": preview_data_url,
            "framePreviews": frame_previews,
            "createdAt": int(time.time()),
        }
        atomic_write_json(row_session_dir / "row_session.json", row_session_doc)

        return {
            "ok": True,
            "rowSessionId": row_session_id,
            "rowSessionDir": str(row_session_dir.resolve()),
            "row": row_spec["row"],
            "rowCode": row_label,
            "frameCount": len(norm_cells),
            "previewDataUrl": preview_data_url,
            "framePreviews": frame_previews,
        }
    finally:
        shutil.rmtree(stage_dir, ignore_errors=True)


def action_apply_row(config: Dict[str, Any], syn: SynthBridge) -> Dict[str, Any]:
    row_spec = resolve_row_spec(cfg_get(config, "row"), str(cfg_get(config, "rowCode", "row_code", default="") or ""))
    atlas_im, atlas_path = _resolve_target_sprite_image(config)
    atlas_rgba = atlas_im.convert("RGBA")

    out_png_raw = str(cfg_get(config, "out_png", "outPng", "output_path", "outputPath", default="") or "").strip()
    if out_png_raw:
        out_path = Path(out_png_raw).expanduser().resolve()
    elif atlas_path is not None:
        out_path = atlas_path
    else:
        raise PipelineError("MISSING_OUT_PNG", "未指定输出精灵图路径 out_png。")

    # Ensure canonical 8x11 grid geometry (1536x2288 standard, or exact 8x11 multiple)
    if atlas_rgba.width % ATLAS_COLS == 0 and atlas_rgba.height % ATLAS_ROWS == 0:
        cw = atlas_rgba.width // ATLAS_COLS
        ch = atlas_rgba.height // ATLAS_ROWS
    else:
        cw, ch = CELL_W, CELL_H
        atlas_rgba = syn._resize_rgba_clean(atlas_rgba, (ATLAS_W, ATLAS_H))

    ref_c0 = matte_image_auto(syn, atlas_rgba.crop((0, 0, cw, ch)))

    # Load frames either from `row_session_dir` OR from dragged-in `image_path` / `imageDataUrl`
    row_session_dir_raw = str(cfg_get(config, "row_session_dir", "rowSessionDir", default="") or "").strip()
    row_session_id = str(cfg_get(config, "rowSessionId", "row_session_id", default="") or "").strip()
    if not row_session_dir_raw and row_session_id:
        cand_dir = Path.home() / ".meow-pet" / "row-sessions" / row_session_id
        if cand_dir.is_dir():
            row_session_dir_raw = str(cand_dir)

    norm_cells: List[Image.Image] = []
    if row_session_dir_raw and os.path.isdir(row_session_dir_raw):
        rs_dir = Path(row_session_dir_raw).resolve()
        rs_json = rs_dir / "row_session.json"
        loaded_from_session: List[Image.Image] = []
        if rs_json.is_file():
            meta = json.loads(rs_json.read_text(encoding="utf-8"))
            if not cfg_get(config, "rowCode", "row_code") and meta.get("rowCode"):
                row_spec = resolve_row_spec(meta.get("row"), str(meta.get("rowCode")))
            for fp_str in meta.get("framePaths", []):
                if fp_str and os.path.isfile(fp_str):
                    with Image.open(fp_str) as fim:
                        fim.load()
                        loaded_from_session.append(fim.convert("RGBA"))
        if len(loaded_from_session) == int(row_spec["count"]):
            norm_cells = [
                c if c.size == (cw, ch) else syn._resize_rgba_clean(c, (cw, ch))
                for c in loaded_from_session
            ]
        elif (rs_dir / "raw_row.png").is_file():
            with Image.open(rs_dir / "raw_row.png") as rim:
                rim.load()
                raw_frames = extract_row_frames(syn, rim, row_spec, orig_path=rs_dir / "raw_row.png")
            norm_cells = normalize_row_frames_to_cells(syn, raw_frames, row_spec, ref_cell=ref_c0, cell_size=(cw, ch))

    if not norm_cells:
        img_path_raw = str(cfg_get(config, "image_path", "imagePath", "path", default="") or "").strip()
        img_data_url = str(cfg_get(config, "imageDataUrl", "image_data_url", "dataUrl", "base64", default="") or "").strip()
        if img_path_raw and os.path.isfile(img_path_raw):
            src_p = Path(img_path_raw).resolve()
            with Image.open(src_p) as sim:
                sim.load()
                raw_frames = extract_row_frames(syn, sim, row_spec, orig_path=src_p)
        elif img_data_url:
            rb, _ = decode_data_url_or_b64(img_data_url)
            with Image.open(io.BytesIO(rb)) as sim:
                sim.load()
                raw_frames = extract_row_frames(syn, sim, row_spec, orig_path=None)
        else:
            raise PipelineError("MISSING_ROW_SOURCE", "未找到重绘暂存目录 row_session_dir 或输入图片 image_path。")
        norm_cells = normalize_row_frames_to_cells(syn, raw_frames, row_spec, ref_cell=ref_c0, cell_size=(cw, ch))

    code = str(row_spec["code"])
    target_row_idx = int(row_spec["row"])
    expected_n = int(row_spec["count"])
    norm_cells = norm_cells[:expected_n]

    # Column slot writing contract:
    # - R04 writes C0..C4 (5 frames) and strictly preserves C5..C7!
    # - R04H writes C5..C7 (3 frames) and strictly preserves C0..C4!
    # - All other rows clear C0..C7 of that row and write C0..C{N-1}.
    if code == "R04":
        write_cols = [0, 1, 2, 3, 4]
        clear_cols = [0, 1, 2, 3, 4]
    elif code == "R04H":
        write_cols = [5, 6, 7]
        clear_cols = [5, 6, 7]
    else:
        write_cols = list(range(expected_n))
        clear_cols = list(range(ATLAS_COLS))

    atlas_arr = np.array(atlas_rgba, dtype=np.uint8)
    ry0 = target_row_idx * ch
    ry1 = (target_row_idx + 1) * ch

    for c_idx in clear_cols:
        cx0, cx1 = c_idx * cw, (c_idx + 1) * cw
        atlas_arr[ry0:ry1, cx0:cx1, :] = 0

    updated_canvas = Image.fromarray(atlas_arr, "RGBA")
    updated_count = 0
    for slot_col, cell_im in zip(write_cols, norm_cells):
        cx0 = slot_col * cw
        clean_cell = cell_im if cell_im.size == (cw, ch) else syn._resize_rgba_clean(cell_im, (cw, ch))
        updated_canvas.paste(clean_cell, (cx0, ry0))
        updated_count += 1

    atomic_save_image(updated_canvas, out_path)
    return {
        "ok": True,
        "updatedFrames": updated_count,
        "row": target_row_idx,
        "rowCode": code,
        "outPng": str(out_path),
    }


# ---------------------------------------------------------------------------
# Main Entrypoint & Strict Single-Line JSON Stdout Guard
# ---------------------------------------------------------------------------

ACTION_DISPATCH: Dict[str, Callable[[Dict[str, Any], SynthBridge], Dict[str, Any]]] = {
    "prepare-bundle": action_prepare_bundle,
    "generate-cartoon": action_generate_cartoon,
    "import-result": action_import_result,
    "prepare-row-bundle": action_prepare_row_bundle,
    "generate-row": action_generate_row,
    "apply-row": action_apply_row,
}


def main() -> int:
    real_stdout = sys.stdout
    sys.stdout = sys.stderr

    parser = argparse.ArgumentParser(description="MeowPet Cartoon Workshop & Single-Row Redraw Pipeline")
    parser.add_argument(
        "--action",
        required=True,
        choices=sorted(ACTION_DISPATCH.keys()),
        help="Pipeline subcommand action to execute",
    )
    parser.add_argument(
        "--config",
        required=True,
        help="Path to JSON configuration file",
    )

    try:
        args = parser.parse_args()
        cfg_path = Path(args.config).expanduser()
        if not cfg_path.is_file():
            raise PipelineError("CONFIG_NOT_FOUND", f"配置文件不存在：{cfg_path}")
        try:
            config = json.loads(cfg_path.read_text(encoding="utf-8"))
        except Exception as exc:
            raise PipelineError("CONFIG_INVALID_JSON", f"配置文件 JSON 解析失败：{exc}") from exc
        if not isinstance(config, dict):
            raise PipelineError("CONFIG_INVALID_TYPE", "配置文件顶层必须为 JSON 对象。")

        syn = SynthBridge(config)
        handler = ACTION_DISPATCH[args.action]
        result = handler(config, syn)
    except PipelineError as pe:
        log_err(f"PipelineError [{pe.code}]: {pe.message}")
        result = {"ok": False, "code": pe.code, "error": pe.message}
    except SystemExit as se:
        code_val = se.code if isinstance(se.code, int) else 1
        if code_val == 0:
            return 0
        result = {"ok": False, "code": "INVALID_CLI_ARGS", "error": "命令行参数不合法，请传入有效的 --action 与 --config。"}
    except Exception as exc:
        log_err("Unhandled exception:\n" + traceback.format_exc())
        result = {"ok": False, "code": "INTERNAL_ERROR", "error": f"内部处理异常：{exc}"}

    json_line = json.dumps(result, ensure_ascii=False)
    real_stdout.write(json_line + "\n")
    real_stdout.flush()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
