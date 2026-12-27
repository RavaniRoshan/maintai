# Maintainer Agents • Contract schemas

[Previous](06-examples.md) · [Index](README.md) · [Next — Example validation](08-validation.md)

The four baseline Draft 2020-12 schemas and the proposed routing schema correspond to the [examples](06-examples.md). Each is stored directly in the Markdown. Use [the validation guide](08-validation.md) to check the examples in place.

- [Repository declaration](#repository-declaration)
- [Adapter request](#adapter-request)
- [Adapter event](#adapter-event)
- [Verification evidence](#verification-evidence)
- [Installation model routing](#installation-model-routing)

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

## Installation model routing

The candidate schema below applies only to the optional operator-owned `model-routing.yaml`
design in [§09](09-model-routing.md). It follows the existing Draft 2020-12, camelCase
and strict YAML conventions. The four existing runtime contracts remain canonical for
their current objects. The runtime embeds the fifth schema for strict routing validation.

In addition to structural validation, resolve names, compare privacy constraints, reject
cycles in the tier graph, and validate selectors using §16 path and identity rules.
Validate supported capabilities and provider parameters against the qualified adapter.
Free-form parameter maps are bounded adapter data. They cannot override destination,
credential, tool, scope or resource controls. `capabilities` includes operator-defined
labels such as `tool-calling` and `structured-output`. Phase 2 fields describe the planned
contract. Supplying a required control before the runtime supports it must fail closed.

`contracts/model-routing.schema.json`

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "Proposed installation model routing file",
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "version": {"const": 1},
    "providers": {
      "type": "object",
      "minProperties": 1,
      "propertyNames": {"$ref": "#/$defs/name"},
      "additionalProperties": {"$ref": "#/$defs/provider"}
    },
    "models": {
      "type": "object",
      "minProperties": 1,
      "propertyNames": {"$ref": "#/$defs/name"},
      "additionalProperties": {"$ref": "#/$defs/model"}
    },
    "profiles": {
      "type": "object",
      "minProperties": 1,
      "propertyNames": {"$ref": "#/$defs/name"},
      "additionalProperties": {"type": "array", "items": {"$ref": "#/$defs/name"}, "minItems": 1, "uniqueItems": true}
    },
    "routing": {"$ref": "#/$defs/routing"},
    "privacy": {"$ref": "#/$defs/privacy"},
    "scopes": {"type": "array", "minItems": 1, "items": {"$ref": "#/$defs/scope"}},
    "budget": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "taskCostMicrosUSD": {"type": "integer", "minimum": 1},
        "issueCostMicrosUSD": {"type": "integer", "minimum": 1},
        "pullRequestCostMicrosUSD": {"type": "integer", "minimum": 1},
        "maintainerCostMicrosUSD": {"type": "integer", "minimum": 1},
        "installationCostMicrosUSD": {"type": "integer", "minimum": 1},
        "dailyCostMicrosUSD": {"type": "integer", "minimum": 1},
        "monthlyCostMicrosUSD": {"type": "integer", "minimum": 1},
        "taskInputTokens": {"type": "integer", "minimum": 1},
        "taskOutputTokens": {"type": "integer", "minimum": 1},
        "taskSeconds": {"type": "integer", "minimum": 1},
        "maxConcurrentInference": {"type": "integer", "minimum": 1},
        "taskGpuSeconds": {"type": "integer", "minimum": 1},
        "maxGpuUtilizationPercent": {"type": "integer", "minimum": 1, "maximum": 100},
        "taskLocalComputeUnits": {"type": "integer", "minimum": 1},
        "onExhaustion": {"enum": ["stop", "require-approval"]}
      }
    }
  },
  "required": ["version", "providers", "models", "profiles", "routing", "privacy"],
  "$defs": {
    "name": {"type": "string", "pattern": "^[a-z][a-z0-9-]{0,62}$"},
    "provider": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "adapter": {"$ref": "#/$defs/name"},
        "endpointURL": {"type": "string", "format": "uri"},
        "authRef": {"type": "string", "minLength": 1},
        "destination": {"enum": ["local", "private", "cloud"]},
        "dataClasses": {"type": "array", "items": {"$ref": "#/$defs/name"}, "minItems": 1, "uniqueItems": true},
        "regions": {"type": "array", "items": {"$ref": "#/$defs/name"}, "minItems": 1, "uniqueItems": true},
        "maxConcurrentInference": {"type": "integer", "minimum": 1}
      },
      "required": ["adapter", "endpointURL", "destination", "dataClasses"]
    },
    "model": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "provider": {"$ref": "#/$defs/name"},
        "modelId": {"type": "string", "minLength": 1},
        "revision": {"type": "string", "minLength": 1},
        "engineBinding": {"$ref": "#/$defs/name"},
        "capabilities": {"type": "array", "items": {"$ref": "#/$defs/name"}, "minItems": 1, "uniqueItems": true},
        "contextTokens": {"type": "integer", "minimum": 1},
        "reasoning": {"type": "object"},
        "pricingMicrosUSDPerMillionTokens": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "input": {"type": "integer", "minimum": 0},
            "output": {"type": "integer", "minimum": 0},
            "cachedInput": {"type": "integer", "minimum": 0}
          },
          "required": ["input", "output"]
        },
        "estimatedLocalComputeUnits": {"type": "integer", "minimum": 1},
        "expectedLatencyMs": {"type": "integer", "minimum": 1},
        "maxConcurrentInference": {"type": "integer", "minimum": 1},
        "enabled": {"type": "boolean"},
        "requiredHardware": {"type": "array", "items": {"$ref": "#/$defs/name"}, "minItems": 1, "uniqueItems": true},
        "minimumMemoryMiB": {"type": "integer", "minimum": 1},
        "requireApproval": {"type": "boolean"},
        "parameters": {"type": "object"}
      },
      "required": ["provider", "modelId", "capabilities", "contextTokens"]
    },
    "scope": {
      "type": "object",
      "additionalProperties": false,
      "required": ["repository"],
      "properties": {
        "repository": {"type": "string", "minLength": 1},
        "maintainer": {"$ref": "#/$defs/name"},
        "privacy": {"$ref": "#/$defs/privacy"},
        "budget": {"$ref": "#/properties/budget"}
      },
      "anyOf": [{"required": ["privacy"]}, {"required": ["budget"]}]
    },
    "selector": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "repository": {"type": "string", "minLength": 1},
        "maintainer": {"$ref": "#/$defs/name"},
        "taskType": {"$ref": "#/$defs/name"},
        "complexity": {"enum": ["low", "medium", "high"]},
        "subsystem": {"$ref": "#/$defs/name"},
        "language": {"$ref": "#/$defs/name"},
        "pathPrefix": {"type": "string", "minLength": 1},
        "minContextTokens": {"type": "integer", "minimum": 1},
        "requiredCapabilities": {"type": "array", "items": {"$ref": "#/$defs/name"}, "minItems": 1, "uniqueItems": true},
        "risk": {"enum": ["low", "medium", "high"]},
        "verificationMinimum": {"enum": ["V0", "V1", "V2", "V3", "V4"]},
        "minRemainingCostMicrosUSD": {"type": "integer", "minimum": 1}
      },
      "minProperties": 1
    },
    "routing": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "defaultProfile": {"$ref": "#/$defs/name"},
        "historicalRanking": {
          "type": "object",
          "additionalProperties": false,
          "required": ["minSamples", "profiles"],
          "properties": {
            "minSamples": {"type": "integer", "minimum": 1},
            "profiles": {"type": "array", "items": {"$ref": "#/$defs/name"}, "minItems": 1, "uniqueItems": true}
          }
        },
        "rules": {
          "type": "array",
          "items": {
            "type": "object",
            "additionalProperties": false,
            "properties": {"match": {"$ref": "#/$defs/selector"}, "profile": {"$ref": "#/$defs/name"}},
            "required": ["match", "profile"]
          },
          "minItems": 1,
          "uniqueItems": true
        },
        "escalation": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "maxTotalAttempts": {"type": "integer", "minimum": 1},
            "maxDepth": {"type": "integer", "minimum": 1},
            "cooldownSeconds": {"type": "integer", "minimum": 0},
            "tiers": {
              "type": "array",
              "items": {
                "type": "object",
                "additionalProperties": false,
                "properties": {
                  "profile": {"$ref": "#/$defs/name"},
                  "fromProfile": {"$ref": "#/$defs/name"},
                  "afterAttempts": {"type": "integer", "minimum": 1},
                  "on": {
                    "type": "array",
                    "items": {
                      "enum": ["reasoning-failure", "reproduction-inconclusive", "verification-failure", "context-exhausted", "capability-insufficient", "ci-failure", "review-rejection", "no-progress", "provider-unavailable", "operator-request"]
                    },
                    "minItems": 1,
                    "uniqueItems": true
                  },
                  "match": {"$ref": "#/$defs/selector"},
                  "requireApproval": {"type": "boolean"}
                },
                "required": ["profile", "fromProfile", "afterAttempts", "on"]
              },
              "minItems": 1,
              "uniqueItems": true
            }
          },
          "required": ["maxTotalAttempts", "maxDepth", "tiers"]
        }
      },
      "required": ["defaultProfile"]
    },
    "privacy": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "mode": {
          "enum": ["local-only", "local-preferred", "private-network-only", "hybrid", "cloud-only"]
        },
        "allowedProviders": {"type": "array", "items": {"$ref": "#/$defs/name"}, "minItems": 1, "uniqueItems": true},
        "allowedRegions": {"type": "array", "items": {"$ref": "#/$defs/name"}, "minItems": 1, "uniqueItems": true},
        "allowCloud": {"type": "boolean"},
        "allowCloudEscalation": {"type": "boolean"}
      },
      "required": ["mode", "allowedProviders"]
    }
  }
}
```

---

[Previous](06-examples.md) · [Index](README.md) · [Next — Example validation](08-validation.md)
