"""Small, deterministic coding fixtures. Only public checks go to the worker."""
from dataclasses import dataclass
import shlex

import plugin_validation as validation


@dataclass
class Case:
    group: str
    goal: str
    initial: dict
    solution: dict
    public: str
    oracle: str
    probe: validation.Probe
    mutant: str = ""


# All expressions are maintained here, never taken from a model.
NUMBERS = [-7, -2, 0, 1, 3, 4, 10, 27]
TEXT = ["", " a ", "Foo Bar", "abc-123", "00", "a_b", "ação"]
LISTS = [[], [1], [-1, 0, 2, 2], [5, 3, 1, 3]]
BUGS = [
    ("clamp to [0,10]", "min(10,max(0,x))", "min(10,x)"),
    ("test even parity", "x%2==0", "x%2==1"),
    ("return sign including zero", "(x>0)-(x<0)", "1 if x>0 else -1"),
    ("round down to multiple of 3", "x//3*3", "int(x/3)*3"),
    ("test inclusive range 0 to 4", "0<=x<=4", "0<x<4"),
    ("count decimal digits ignoring sign", "len(str(abs(x)))", "len(str(x))"),
    ("absolute distance to 3", "abs(x-3)", "x-3"),
    ("wrap clock hours", "x%24", "x"),
    ("convert Celsius to Fahrenheit", "x*9/5+32", "x*5/9+32"),
    ("sum from 1 to x or zero for nonpositive", "sum(range(1,x+1))", "sum(range(x))"),
    ("trim both ends", "x.strip()", "x.lstrip()"),
    ("case insensitive equality with foo bar", "x.lower()=='foo bar'", "x=='foo bar'"),
    ("remove hyphens only", "x.replace('-','')", "x.replace('_','')"),
    ("reverse text", "x[::-1]", "x[:0:-1]"),
    ("count spaces", "x.count(' ')", "len(x.split())-1"),
    ("remove duplicates preserving order", "list(dict.fromkeys(x))", "sorted(set(x))"),
    ("sum positive items", "sum(i for i in x if i>0)", "sum(x)"),
    ("first element or None", "x[0] if x else None", "x[0]"),
    ("median element using upper middle or None", "sorted(x)[len(x)//2] if x else None", "x[len(x)//2] if x else None"),
    ("return items at even indices", "x[::2]", "x[1::2]"),
]
FEATURES = [
    ("square", "x*x"), ("cube", "x**3"), ("absolute value", "abs(x)"),
    ("next multiple of 5 at or above x", "-(-x//5)*5"), ("invert sign", "-x"),
    ("test divisibility by 3", "x%3==0"), ("integer to binary digits with optional sign", "format(x,'b')"),
    ("count set bits of magnitude", "x.bit_count()"), ("return last digit of magnitude", "abs(x)%10"),
    ("convert minutes to seconds", "60*x"),
    ("lowercase trimmed text", "x.strip().lower()"), ("split into words", "x.split()"),
    ("test ASCII", "x.isascii()"), ("mask all but last two characters", "'*'*max(0,len(x)-2)+x[-2:]"),
    ("count lowercase a", "x.count('a')"), ("sort descending", "sorted(x,reverse=True)"),
    ("count distinct elements", "len(set(x))"), ("remove zeros", "[i for i in x if i]"),
    ("rotate left by one", "x[1:]+x[:1]"), ("return maximum or None", "max(x,default=None)"),
]


def function(expr):
    return f"def solve(x):\n    return {expr}\n"


def python_check(code):
    return "python3 -B -c " + shlex.quote(code)


def examples(expr, values):
    # Only the fixed source expressions above are evaluated.
    solve = eval("lambda x: " + expr, {"__builtins__": __builtins__})
    return [(x, solve(x)) for x in values]


def regression_hint(bug, pairs):
    """Describe a failing input using only trusted, pre-task fixture data."""
    for x, expected in pairs:
        try:
            actual = examples(bug, [x])[0][1]
        except IndexError:
            observed = "raised IndexError"
        else:
            if type(actual) is type(expected) and actual == expected:
                continue
            observed = f"returned {actual!r}"
        return f"The original solve({x!r}) {observed}, expected {expected!r}. Fix the general rule and recheck this input."
    raise ValueError("the regression needs a distinguishing example")


def cases():
    for i, (goal, expr, bug) in enumerate(BUGS):
        values = NUMBERS if i < 10 else TEXT if i < 15 else LISTS
        extra = ([-8, -1, 0, 2, 4, 5, 11, 25] if i < 10 else ["Hi!", "  x  ", "B-é", "a a", "Foo bAr", "é"] if i < 15
                 else [[4, -2, 4], [8, 3], [0, 0], [-1], []])
        for group, spec, answer in [("bug", goal, expr), ("feature", *FEATURES[i])]:
            pairs = examples(answer, values)
            check = "from app import solve\n"
            public = python_check(check + f"assert solve({values[0]!r})=={pairs[0][1]!r}")
            oracle = check + f"for x,y in {pairs!r}: assert solve(x)==y and type(solve(x))==type(y)"
            probes = examples(answer, extra)
            hint = regression_hint(bug, probes) if group == "bug" else ""
            yield Case(group, f"Implement app.solve(x) to {spec}. Inputs include {values!r}.",
                       {"app.py": function(bug if group == "bug" else "None")},
                       {"app.py": function(answer)}, public, oracle, validation.behavior(group, probes, hint))
        if i < 15:
            original = function(expr)
            yield Case("refactor", f"Extract the computation ({goal}) from app.solve into app.compute(x). Keep solve(x) delegating to compute(x).",
                       {"app.py": original}, {"app.py": original.replace("solve", "compute") + function("compute(x)")},
                       python_check("from app import solve,compute"),
                       f"import app\nfor x,y in {examples(expr, values)!r}: assert app.compute(x)==app.solve(x)==y\napp.compute=lambda x:'sentinel'\nassert app.solve(0)=='sentinel'", validation.behavior('refactor', examples(expr, extra)))
            yield Case("tests", f"Add test_app.py with top-level assertions for app.solve(x) to {goal}. Cover {values!r}. Detect incorrect implementation {bug}.",
                       {"app.py": original}, {"test_app.py": f"from app import solve\nfor x,y in {examples(expr, values)!r}: assert solve(x)==y\n"},
                       python_check("import test_app"), "import test_app", validation.test_execution(values, examples(expr, values)), function(bug))
        if i < 10:
            yield Case("multi", f"Create core.compute(x) to {goal} for integers. Implement app.solve(x) returning a dict with key result from core.compute.",
                       {"app.py": function("None")}, {"core.py": function(expr).replace("solve", "compute"), "app.py": "import core\n"+function("{'result':core.compute(x)}")},
                       python_check("from app import solve\nfrom core import compute"),
                       f"import app,core\nfor x,y in {examples(expr, NUMBERS)!r}: assert core.compute(x)==y and app.solve(x)==dict(result=y)", validation.behavior("multi", examples(expr, extra)))
    for sql in ["count(*)", "sum(price)", "min(price)", "max(price)", "avg(price)", "count(distinct price)",
                "sum(price*qty)", "sum(qty)", "count(*) where qty>1", "max(price) where qty>1"]:
        agg, _, where = sql.partition(" where ")
        query = f"select {agg} from items" + (" where "+where if where else "")
        body = "def solve(db):\n    return db.execute("+repr(query)+").fetchone()[0]\n"
        yield Case("database", f"app.solve(db) must return SQLite {sql} on items(price,qty) as scalar, preserving SQL NULL.",
                   {"app.py": function("None")}, {"app.py": body}, python_check("from app import solve"),
                   f"""import sqlite3,app
db=sqlite3.connect(':memory:')
db.execute('create table items(price,qty)')
for row in [None,(3,2),(1,5),(3,1),(None,2)]:
 if row: db.execute('insert into items values(?,?)',row)
 expected=db.execute({query!r}).fetchone()[0]
 assert app.solve(db)==expected""", validation.database(query))
    for tag, attr in [("button", 'type="button"'), ("a", 'href="/"'), ("label", 'for="user"'),
                      ("h1", 'id="title"'), ("div", 'role="alert"'), ("span", 'aria-live="polite"'),
                      ("li", 'role="option"'), ("nav", 'aria-label="main"'), ("p", 'class="help"'), ("output", 'for="count"')]:
        template = "<"+tag+" "+attr+">{}</"+tag+">"
        yield Case("frontend", f"Render HTML in app.solve(x) using exact template {template}. Escape x like html.escape with quotes.",
                   {"app.py": function("x")}, {"app.py": "import html\n"+function(repr(template)+".format(html.escape(x))")},
                   python_check("from app import solve\nassert solve('ok')=="+repr(template.format("ok"))),
                   "import app,html\nfor x in ['','<tag>',\"a&b'\\\"\",'ação']: assert app.solve(x)=="+repr(template)+".format(html.escape(x))", validation.markup(template))
