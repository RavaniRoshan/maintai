# Maintainer Agents • Contract schemas

[Previous](06-examples.md) · [Index](README.md) · [Next — Example validation](08-validation.md)

These four proposed Draft 2020-12 schemas correspond to the [examples](06-examples.md). Each is stored directly in the Markdown. Use [the validation guide](08-validation.md) to check the examples in place.

- [Repository declaration](#repository-declaration)
- [Adapter request](#adapter-request)
- [Adapter event](#adapter-event)
- [Verification evidence](#verification-evidence)

## Repository declaration

Portable declaration for both execution profiles.

`contracts/maintainer.schema.json`

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "Maintainer v1 | declaration",
  "type": "object",
  "properties": {
    "apiVersion": {
      "const": "maintainer/v1"
    },
    "kind": {
      "const": "Maintainer"
    },
    "metadata": {
      "type": "object",
      "properties": {
        "name": {
          "type": "string",
          "pattern": "^[a-z][a-z0-9-]{0,62}$"
        }
      },
      "required": [
        "name"
      ],
      "additionalProperties": false
    },
    "spec": {
      "type": "object",
      "properties": {
        "mode": {
          "type": "string",
          "enum": [
            "daemon",
            "oneshot"
          ]
        },
        "source": {
          "type": "string",
          "enum": [
            "github",
            "local"
          ]
        },
        "agents": {
          "type": "array",
          "minItems": 1,
          "uniqueItems": true,
          "items": {
            "$ref": "#/$defs/agent"
          },
          "maxItems": 64
        },
        "verification": {
          "type": "object",
          "properties": {
            "readyMinimum": {
              "type": "string",
              "enum": [
                "V3",
                "V4"
              ]
            },
            "allowDraft": {
              "type": "boolean"
            }
          },
          "required": [
            "readyMinimum",
            "allowDraft"
          ],
          "additionalProperties": false
        },
        "memory": {
          "type": "object",
          "properties": {
            "observations": {
              "type": "string",
              "enum": [
                "scoped",
                "private"
              ]
            },
            "skills": {
              "type": "string",
              "enum": [
                "approved",
                "disabled"
              ]
            }
          },
          "required": [
            "observations",
            "skills"
          ],
          "additionalProperties": false
        }
      },
      "required": [
        "mode",
        "source",
        "agents",
        "verification",
        "memory"
      ],
      "additionalProperties": false,
      "allOf": [
        {
          "if": {
            "properties": {
              "source": {
                "const": "local"
              }
            }
          },
          "then": {
            "properties": {
              "agents": {
                "items": {
                  "properties": {
                    "triggers": {
                      "items": {
                        "type": "string",
                        "enum": [
                          "manual",
                          "schedule"
                        ]
                      }
                    }
                  }
                }
              }
            }
          }
        },
        {
          "if": {
            "properties": {
              "mode": {
                "const": "oneshot"
              }
            }
          },
          "then": {
            "properties": {
              "agents": {
                "items": {
                  "properties": {
                    "triggers": {
                      "const": [
                        "manual"
                      ]
                    }
                  }
                }
              }
            }
          }
        }
      ]
    }
  },
  "required": [
    "apiVersion",
    "kind",
    "metadata",
    "spec"
  ],
  "additionalProperties": false,
  "$defs": {
    "agent": {
      "type": "object",
      "properties": {
        "name": {
          "type": "string",
          "pattern": "^[a-z][a-z0-9-]{0,62}$"
        },
        "engine": {
          "type": "string",
          "pattern": "^[a-z][a-z0-9-]{0,62}$"
        },
        "instructions": {
          "type": "string",
          "minLength": 1,
          "maxLength": 4096
        },
        "writePaths": {
          "type": "array",
          "minItems": 1,
          "uniqueItems": true,
          "items": {
            "type": "string",
            "pattern": "^[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)*$",
            "maxLength": 255
          },
          "maxItems": 64
        },
        "triggers": {
          "type": "array",
          "minItems": 1,
          "uniqueItems": true,
          "items": {
            "type": "string",
            "enum": [
              "manual",
              "issue",
              "label",
              "schedule"
            ]
          },
          "maxItems": 4
        },
        "scheduleUTC": {
          "type": "string",
          "pattern": "^[0-9*/,-]+( [0-9*/,-]+){4}$"
        },
        "authorization": {
          "type": "string",
          "enum": [
            "trusted",
            "auto-confirmed"
          ]
        },
        "checks": {
          "type": "array",
          "minItems": 1,
          "uniqueItems": true,
          "items": {
            "type": "string",
            "pattern": "^[a-z][a-z0-9-]{0,62}$"
          },
          "maxItems": 64
        },
        "limits": {
          "type": "object",
          "properties": {
            "taskSeconds": {
              "type": "integer",
              "minimum": 1
            },
            "maxAttempts": {
              "type": "integer",
              "minimum": 1
            },
            "maxRevisions": {
              "type": "integer",
              "minimum": 0
            },
            "maxParallel": {
              "type": "integer",
              "minimum": 1
            }
          },
          "required": [
            "taskSeconds",
            "maxAttempts",
            "maxRevisions",
            "maxParallel"
          ],
          "additionalProperties": false
        }
      },
      "required": [
        "name",
        "engine",
        "instructions",
        "writePaths",
        "triggers",
        "authorization",
        "checks",
        "limits"
      ],
      "additionalProperties": false,
      "if": {
        "properties": {
          "triggers": {
            "contains": {
              "const": "schedule"
            }
          }
        }
      },
      "then": {
        "required": [
          "scheduleUTC"
        ]
      },
      "else": {
        "not": {
          "required": [
            "scheduleUTC"
          ]
        }
      }
    }
  }
}
```

## Adapter request

Inputs to the engine, including scope restrictions for investigation.

`contracts/request.schema.json`

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "Maintainer v1 | adapter request",
  "type": "object",
  "properties": {
    "version": {
      "const": 1
    },
    "taskId": {
      "type": "string",
      "pattern": "^[a-zA-Z0-9._-]{1,96}$"
    },
    "runId": {
      "type": "string",
      "pattern": "^[a-zA-Z0-9._-]{1,96}$"
    },
    "base": {
      "type": "string",
      "pattern": "^([a-f0-9]{40}|[a-f0-9]{64})$"
    },
    "mode": {
      "type": "string",
      "enum": [
        "investigate",
        "implement",
        "revise"
      ]
    },
    "writePaths": {
      "type": "array",
      "items": {
        "type": "string",
        "pattern": "^[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)*$",
        "maxLength": 255
      },
      "uniqueItems": true,
      "maxItems": 64
    },
    "objective": {
      "type": "string",
      "minLength": 1,
      "maxLength": 4096
    },
    "contextRefs": {
      "type": "array",
      "items": {
        "type": "string",
        "pattern": "^[a-zA-Z0-9._-]{1,96}$"
      },
      "uniqueItems": true,
      "maxItems": 32
    },
    "limits": {
      "type": "object",
      "properties": {
        "remainingSeconds": {
          "type": "integer",
          "minimum": 1
        },
        "remainingAttempts": {
          "type": "integer",
          "minimum": 1
        },
        "maxOutputBytes": {
          "type": "integer",
          "minimum": 1
        }
      },
      "required": [
        "remainingSeconds",
        "remainingAttempts",
        "maxOutputBytes"
      ],
      "additionalProperties": false
    }
  },
  "required": [
    "version",
    "taskId",
    "runId",
    "base",
    "mode",
    "writePaths",
    "objective",
    "contextRefs",
    "limits"
  ],
  "additionalProperties": false,
  "allOf": [
    {
      "if": {
        "properties": {
          "mode": {
            "const": "investigate"
          }
        }
      },
      "then": {
        "properties": {
          "writePaths": {
            "maxItems": 0
          }
        }
      },
      "else": {
        "properties": {
          "writePaths": {
            "minItems": 1
          }
        }
      }
    }
  ]
}
```

## Adapter event

One normalized adapter event per record. The stream also needs sequence and terminal-event checks.

`contracts/event.schema.json`

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "Maintainer v1 | adapter event",
  "type": "object",
  "properties": {
    "version": {
      "const": 1
    },
    "taskId": {
      "type": "string",
      "pattern": "^[a-zA-Z0-9._-]{1,96}$"
    },
    "runId": {
      "type": "string",
      "pattern": "^[a-zA-Z0-9._-]{1,96}$"
    },
    "sequence": {
      "type": "integer",
      "minimum": 1
    },
    "type": {
      "type": "string",
      "enum": [
        "progress",
        "usage",
        "result",
        "error"
      ]
    },
    "data": {
      "type": "object"
    }
  },
  "required": [
    "version",
    "taskId",
    "runId",
    "sequence",
    "type",
    "data"
  ],
  "additionalProperties": false,
  "oneOf": [
    {
      "properties": {
        "type": {
          "const": "progress"
        },
        "data": {
          "type": "object",
          "properties": {
            "message": {
              "type": "string",
              "minLength": 1,
              "maxLength": 4096
            }
          },
          "required": [
            "message"
          ],
          "additionalProperties": false
        }
      }
    },
    {
      "properties": {
        "type": {
          "const": "usage"
        },
        "data": {
          "type": "object",
          "properties": {
            "inputTokens": {
              "type": "integer",
              "minimum": 0
            },
            "outputTokens": {
              "type": "integer",
              "minimum": 0
            },
            "costMicrosUSD": {
              "type": [
                "integer",
                "null"
              ],
              "minimum": 0
            }
          },
          "required": [
            "inputTokens",
            "outputTokens",
            "costMicrosUSD"
          ],
          "additionalProperties": false
        }
      }
    },
    {
      "properties": {
        "type": {
          "const": "result"
        },
        "data": {
          "type": "object",
          "properties": {
            "outcome": {
              "type": "string",
              "enum": [
                "proposed",
                "blocked",
                "no-change"
              ]
            },
            "summary": {
              "type": "string",
              "minLength": 1,
              "maxLength": 4096
            }
          },
          "required": [
            "outcome",
            "summary"
          ],
          "additionalProperties": false
        }
      }
    },
    {
      "properties": {
        "type": {
          "const": "error"
        },
        "data": {
          "type": "object",
          "properties": {
            "code": {
              "type": "string",
              "pattern": "^[a-zA-Z0-9._-]{1,96}$"
            },
            "message": {
              "type": "string",
              "minLength": 1,
              "maxLength": 4096
            }
          },
          "required": [
            "code",
            "message"
          ],
          "additionalProperties": false
        }
      }
    }
  ]
}
```

## Verification evidence

The runtime records evidence and a proposed disposition. Authorization and current policy still control publication.

`contracts/evidence.schema.json`

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "Maintainer v1 | evidence record",
  "type": "object",
  "properties": {
    "version": {
      "const": 1
    },
    "taskId": {
      "type": "string",
      "pattern": "^[a-zA-Z0-9._-]{1,96}$"
    },
    "runId": {
      "type": "string",
      "pattern": "^[a-zA-Z0-9._-]{1,96}$"
    },
    "base": {
      "type": "string",
      "pattern": "^([a-f0-9]{40}|[a-f0-9]{64})$"
    },
    "candidateTree": {
      "type": "string",
      "pattern": "^([a-f0-9]{40}|[a-f0-9]{64})$"
    },
    "environmentRef": {
      "type": "string",
      "pattern": "^[a-zA-Z0-9._-]{1,96}$"
    },
    "witnessRef": {
      "type": "string",
      "pattern": "^[a-zA-Z0-9._-]{1,96}$"
    },
    "baseWitness": {
      "type": "string",
      "enum": [
        "expected-failure",
        "pass",
        "inconclusive",
        "missing"
      ]
    },
    "candidateWitness": {
      "type": "string",
      "enum": [
        "pass",
        "fail",
        "inconclusive",
        "missing"
      ]
    },
    "existingFailures": {
      "type": "array",
      "items": {
        "type": "string",
        "pattern": "^[a-zA-Z0-9._-]{1,96}$"
      }
    },
    "newFailures": {
      "type": "array",
      "items": {
        "type": "string",
        "pattern": "^[a-zA-Z0-9._-]{1,96}$"
      }
    },
    "suiteIntact": {
      "type": "boolean"
    },
    "requiredChecksPassed": {
      "type": "boolean"
    },
    "integrationPassed": {
      "type": "boolean"
    },
    "grade": {
      "type": "string",
      "enum": [
        "V0",
        "V1",
        "V2",
        "V3",
        "V4"
      ]
    },
    "disposition": {
      "type": "string",
      "enum": [
        "ready",
        "draft",
        "blocked"
      ]
    },
    "gaps": {
      "type": "array",
      "items": {
        "type": "string",
        "minLength": 1,
        "maxLength": 4096
      }
    }
  },
  "required": [
    "version",
    "taskId",
    "runId",
    "base",
    "candidateTree",
    "environmentRef",
    "witnessRef",
    "baseWitness",
    "candidateWitness",
    "existingFailures",
    "newFailures",
    "suiteIntact",
    "requiredChecksPassed",
    "integrationPassed",
    "grade",
    "disposition",
    "gaps"
  ],
  "additionalProperties": false,
  "allOf": [
    {
      "if": {
        "properties": {
          "grade": {
            "type": "string",
            "enum": [
              "V3",
              "V4"
            ]
          }
        }
      },
      "then": {
        "properties": {
          "baseWitness": {
            "const": "expected-failure"
          },
          "candidateWitness": {
            "const": "pass"
          },
          "suiteIntact": {
            "const": true
          },
          "requiredChecksPassed": {
            "const": true
          },
          "newFailures": {
            "maxItems": 0
          }
        }
      }
    },
    {
      "if": {
        "properties": {
          "grade": {
            "const": "V4"
          }
        }
      },
      "then": {
        "properties": {
          "integrationPassed": {
            "const": true
          }
        }
      }
    },
    {
      "if": {
        "properties": {
          "disposition": {
            "const": "ready"
          }
        }
      },
      "then": {
        "properties": {
          "grade": {
            "type": "string",
            "enum": [
              "V3",
              "V4"
            ]
          }
        }
      }
    },
    {
      "if": {
        "properties": {
          "disposition": {
            "const": "draft"
          }
        }
      },
      "then": {
        "properties": {
          "grade": {
            "type": "string",
            "enum": [
              "V1",
              "V2",
              "V3",
              "V4"
            ]
          },
          "gaps": {
            "minItems": 1
          }
        }
      }
    },
    {
      "if": {
        "anyOf": [
          {
            "properties": {
              "suiteIntact": {
                "const": false
              }
            }
          },
          {
            "properties": {
              "newFailures": {
                "minItems": 1
              }
            }
          },
          {
            "properties": {
              "candidateWitness": {
                "const": "fail"
              }
            }
          }
        ]
      },
      "then": {
        "properties": {
          "disposition": {
            "const": "blocked"
          }
        }
      }
    }
  ]
}
```

---

[Previous](06-examples.md) · [Index](README.md) · [Next — Example validation](08-validation.md)
