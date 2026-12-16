"""Host-side behavioral checks. Keep the scoring oracle separate."""
from dataclasses import dataclass


@dataclass(frozen=True)
class Probe:
    code: str
    hint: str
    requirement: str


def behavior(group, pairs, regression=""):
    # Use additional planner examples and essential boundaries such as zero.
    x, y = pairs[0]
    expected = dict(result=y) if group == "multi" else y
    requirement = f"Example: app.solve({x!r}) must return {expected!r}. Preserve the output type."
    code = "import app\n"
    if group == "multi":
        code += "import core\n"
    code += f"for x,y in {pairs!r}:\n"
    if group == "multi":
        code += " v=core.compute(x)\n assert type(v) is type(y) and v==y\n y=dict(result=y)\n"
    code += " v=app.solve(x)\n assert type(v) is type(y) and v==y\n"
    hint = regression or "Verify value and type at boundaries, including negative, empty or repeated inputs where applicable."
    if group == "refactor":
        code += "app.compute=lambda x:42\nassert app.solve(None)==42\n"
        hint = "Keep the computation in compute. Call it dynamically from solve and return its result unchanged."
    if group == "multi":
        code += "import importlib\ncore.compute=lambda x:42\nimportlib.reload(app)\nassert app.solve(2)==dict(result=42)\n"
        hint = "Use import core, call core.compute(x) and wrap its exact value in a dictionary under 'result'."
        if isinstance(y, bool):
            # A single true/false example may also satisfy a different predicate.
            requirement += " " + ", ".join(f"compute({v}) -> {result}" for v, result in pairs if v in (0, 2, 5)) + "."
        requirement += " Call core.compute(x) and return its value under the key 'result'."
    return Probe(code, hint + " " + requirement, requirement)


def test_execution(values, pairs):
    # Observe coverage on the original function. Then independently break a
    # single call and require a real assertion, not any nonzero exit code.
    code = f"""import app,importlib
seen=[]
original=app.solve
def observe(x):
 seen.append(x)
 return original(x)
app.solve=observe
import test_app
assert all(x in seen for x in {values!r})
app.solve=lambda x: 123456 if x=={values[-1]!r} else original(x)
try:
 importlib.reload(test_app)
except AssertionError:
 pass
else:
 raise AssertionError('missed changed value')
"""
    requirement = ("Run assertions directly on import, outside functions and __main__ guards. "
                   f"An expected example is {pairs[-1][0]!r} -> {pairs[-1][1]!r}.")
    hint = ("Cover each specified input with independent expected values. "
            "Use tolerances for floating point and keep Unicode characters intact. " + requirement)
    return Probe(code, hint, requirement)


def database(query):
    code = f"""import sqlite3,app
with sqlite3.connect(':memory:') as db:
 db.execute('create table items(price,qty)')
 for data in [[],[(None,1)],[(7,3),(-2,1),(7,1)]]:
  db.executemany('insert into items values(?,?)', data)
  assert app.solve(db)==db.execute({query!r}).fetchone()[0]
"""
    return Probe(code, "Use the supplied connection; check empty tables, NULL, duplicates and the filter. Return one scalar.",
                 "Use the existing sqlite3 connection db, including empty tables and rows with NULLs.")


def markup(template):
    code = f"""import app,html
x='A < B & "quoted"'
assert app.solve(x)=={template!r}.format(html.escape(x))"""
    return Probe(code, "Escape the text only, preserving exact tag and attribute syntax.",
                 "Preserve the exact markup with escaped ampersands and quotes in the input.")
