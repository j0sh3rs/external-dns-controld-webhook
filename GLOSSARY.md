# Control D webhook

Keeps Control D custom rules in step with the DNS records ExternalDNS wants, without touching rules a person made.

## Language

**Owned rule**:
A root rule that carries the owner comment. It is the only kind of rule the webhook reads, changes or deletes.
_Avoid_: managed rule, our rule

**Collision**:
A hostname whose existing rule is not an **Owned rule**. The webhook leaves it alone and counts it.
_Avoid_: conflict, clash

**Recreate**:
Replacing an **Owned rule** by deleting and then creating it, because Control D cannot clear a field in place. The hostname has no rule between the two calls.
_Avoid_: replace, reset

**Managed profile**:
A Control D profile the webhook may write to.
_Avoid_: target profile, allowed profile

**Designator**:
The annotation that names which **Managed profiles** an endpoint is written to.
_Avoid_: profile tag, selector
