#!/usr/bin/env python3
"""Проверка RouterOS /app YAML по схеме tikoci (копия в scripts/routeros-app-yaml.schema.json)."""
import json
import os
import sys

import yaml
from jsonschema.validators import validator_for

here = os.path.dirname(os.path.abspath(__file__))
with open(os.path.join(here, "routeros-app-yaml.schema.json"), encoding="utf-8") as f:
    schema = json.load(f)
cls = validator_for(schema)
cls.check_schema(schema)
validator = cls(schema)

fail = 0
# RouterOS читает [/file/get ... contents] не больше ~4 КиБ (ограничение скриптов RouterOS): файл для
# `/app/add yaml=[/file/get ...]` должен быть заметно меньше. Для app.yaml держим запас до 4000 байт.
SIZE_LIMIT = 4000


def load(path):
    """Файл приложения (словарь) или магазин приложений (массив из одного словаря) -> (словарь, ошибки)."""
    with open(path, encoding="utf-8") as f:
        raw = f.read()
    doc = yaml.safe_load(raw)
    errors = []
    if isinstance(doc, list):
        if len(doc) != 1 or not isinstance(doc[0], dict):
            return {}, ["магазин приложений: ожидается массив ровно из одного приложения"]
        doc = doc[0]
    elif not isinstance(doc, dict):
        return {}, ["ожидается словарь приложения или массив приложений"]
    if os.path.basename(path) == "app.yaml" and len(raw.encode("utf-8")) >= SIZE_LIMIT:
        errors.append(f"размер {len(raw.encode('utf-8'))} байт: больше {SIZE_LIMIT}, [/file/get contents] может обрезать")
    return doc, errors


for path in sys.argv[1:]:
    doc, errors = load(path)
    errors += [f"{e.message} (в {list(e.absolute_path) or 'корне'})" for e in validator.iter_errors(doc)]
    for name, svc in (doc.get("services") or {}).items():
        for k, v in (svc.get("environment") or {}).items():
            if isinstance(v, bool):
                errors.append(f"environment.{k} в '{name}': bool {v}, нужна строка в кавычках")
    for e in errors:
        print(f"FAIL {path}: {e}")
    if not errors:
        print(f"OK   {path}")
    fail += len(errors)
sys.exit(1 if fail else 0)
