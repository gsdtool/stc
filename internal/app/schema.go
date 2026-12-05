package app

// kindSchema is the JSON Schema of kind.yaml, printed by stc schema kind. It describes what
// loadKind accepts; the checks that need more than a schema, such as a default that is not one of
// the choices, are refusals of stc.
const kindSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "stc kind.yaml",
  "description": "A kind of stc: the parameters, includes, next text and examples of the templates in its directory.",
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "description": {
      "type": "string",
      "description": "What the kind adds to a project; the first line is shown by stc list."
    },
    "params": {
      "type": "object",
      "description": "The parameters of the kind, given as name=value on the command line or in with of an include.",
      "propertyNames": { "pattern": "^[a-z][a-z0-9_]*$", "not": { "enum": ["project", "item", "index", "at"] } },
      "additionalProperties": {
        "type": "object",
        "additionalProperties": false,
        "properties": {
          "help": { "type": "string", "description": "One line shown by stc show." },
          "type": {
            "enum": ["string", "words", "list", "bool"],
            "default": "string",
            "description": "string: any text; words: words of Latin letters and digits, as for snake and Camel; list: comma-separated items; bool: true or false."
          },
          "choices": {
            "type": "array",
            "items": { "type": "string" },
            "description": "The allowed values of a string or words parameter."
          },
          "pattern": {
            "type": "string",
            "description": "A regular expression (Go RE2) that the whole value matches, or each item of a list; not for bool."
          },
          "default": {
            "type": "string",
            "description": "The value when the parameter is not given; a parameter without a default is required."
          }
        }
      }
    },
    "data": {
      "type": "object",
      "description": "Values read when the kind is applied, in order: the JSON or YAML output of a command, or a file. A data is {{.<name>}} in templates and in include fields.",
      "propertyNames": { "pattern": "^[a-z][a-z0-9_]*$", "not": { "enum": ["project", "item", "index"] } },
      "additionalProperties": {
        "type": "object",
        "additionalProperties": false,
        "properties": {
          "run": {
            "type": "array",
            "minItems": 1,
            "items": { "type": "string" },
            "description": "Templates: the command and its arguments, run in the project root; a command with a / is from the project root."
          },
          "file": { "type": "string", "description": "Template: a JSON or YAML file, from the project root." },
          "timeout": { "type": "string", "description": "How long the command may run, such as 30s; 1m by default." }
        },
        "oneOf": [{ "required": ["run"] }, { "required": ["file"] }]
      }
    },
    "include": {
      "type": "array",
      "description": "Kinds applied with this one, in order, after its own templates.",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["kind"],
        "properties": {
          "kind": { "type": "string", "description": "The included kind." },
          "at": { "type": "string", "description": "Template: where the kind is applied, relative to where this kind is applied; from the project root when it starts with /." },
          "each": { "type": "string", "description": "A list parameter or a data that is a list: the include is applied once per item, with {{.item}} and {{.index}}." },
          "if": { "type": "string", "description": "Template: the include is applied when it gives true." },
          "with": {
            "type": "object",
            "propertyNames": { "pattern": "^[a-z][a-z0-9_]*$" },
            "additionalProperties": { "type": "string" },
            "description": "Templates: the parameters the included kind gets."
          }
        }
      }
    },
    "after": {
      "type": "array",
      "description": "Commands run after a successful write, in plan order, each once in the tree; skipped with -no-run.",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["run"],
        "properties": {
          "run": {
            "type": "array",
            "minItems": 1,
            "items": { "type": "string" },
            "description": "Templates: the command and its arguments; a command with a / is from the project root."
          },
          "dir": { "type": "string", "description": "Template: the directory it runs in, relative to where the kind is applied." },
          "timeout": { "type": "string", "description": "How long the command may run, such as 5m; 10m by default." }
        }
      }
    },
    "next": { "type": "string", "description": "Template: printed after a successful run." },
    "delims": {
      "type": "array",
      "items": { "type": "string", "minLength": 1, "pattern": "^\\S+$" },
      "minItems": 2,
      "maxItems": 2,
      "description": "The delimiters of the text of the templates instead of {{ and }}, such as [\"[[\", \"]]\"], for files that have {{ of their own. Paths, kind.yaml and partials keep {{ and }}."
    },
    "inserts": {
      "type": "object",
      "propertyNames": { "pattern": "^[A-Za-z][A-Za-z0-9_-]*$" },
      "additionalProperties": { "enum": ["block", "lines"] },
      "description": "How the insert templates of an anchor put their text in: block (the default), the text once, refused when the file has it; lines, each line the file does not have yet, such as imports."
    },
    "examples": {
      "type": "array",
      "description": "Parameter sets stc check plans, and stc show prints as commands.",
      "items": {
        "type": "object",
        "propertyNames": { "pattern": "^[a-z][a-z0-9_]*$" },
        "additionalProperties": { "type": ["string", "number", "boolean"] }
      }
    }
  }
}
`

// configSchema is the JSON Schema of config.yaml, printed by stc schema config.
const configSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "stc config.yaml",
  "description": "Project-wide values of stc, {{.project.<key>}} in every template.",
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "values": {
      "type": "object",
      "propertyNames": { "pattern": "^[a-z][a-z0-9_]*$" },
      "additionalProperties": { "type": ["string", "number", "boolean"] }
    },
    "sources": {
      "type": "object",
      "description": "Repositories of kinds shared by projects; their kinds are <source>/<kind>. stc fetch pins each in .stc/sources.lock.",
      "propertyNames": { "pattern": "^[a-z][a-z0-9_]*$" },
      "additionalProperties": {
        "type": "object",
        "additionalProperties": false,
        "required": ["git", "ref"],
        "properties": {
          "git": { "type": "string", "description": "The URL git fetches the repository from." },
          "ref": { "type": "string", "description": "A tag, a branch or a commit." },
          "trust": { "type": "boolean", "description": "Its kinds may run data and after commands; without it they only create and insert." }
        }
      }
    },
    "check": {
      "type": "array",
      "description": "Commands stc check runs with each example applied in a copy of the project, after its after commands: the output of the kinds must build.",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["run"],
        "properties": {
          "run": { "type": "array", "minItems": 1, "items": { "type": "string" }, "description": "The command and its arguments, run from the root of the copy; a command with a / is from there." },
          "timeout": { "type": "string", "description": "How long the command may run, such as 5m; 10m by default." }
        }
      }
    }
  }
}
`
