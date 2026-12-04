# Managing risks

Risks are items of a risk type, so they have owners, comments, history and links like any other work. ProWiki
adds scoring, treatment and acceptance on top, and **Risks** in the left menu gathers them from every space
you can see.

![The risk register](../images/guide/risks.png)

## The register

The register shows counts of risks, risks above appetite, acceptances waiting for a decision and reviews
that are due. Two heat maps show where the risks sit before and after treatment, and the table lists each
risk with its owner, inherent and residual level, treatment, status and next review. Filter by space,
include closed risks, or export to **Excel** or **CSV**.

## Recording a risk

1. In a space, create an item of the **Risk** type, such as *Ransomware encrypts file servers*.
2. On the risk, fill in the category, owner, threat, vulnerability and affected assets.
3. Score **likelihood** and **impact**. The inherent score and level are calculated from the matrix.
4. Choose a **treatment**: mitigate, accept, transfer or avoid, and describe the plan.
5. Score the **residual** likelihood and impact you expect once the treatment is in place.
6. Set a **review date**. The review shows up in the [annual wheel](management-systems.md).

Link [controls](compliance.md) to the risk to show how it is mitigated; they are listed on the risk.

## Acceptance

Choosing **accept** sends the risk for a decision. Risks whose residual score is within the organisation's
appetite are approved by the people the matrix settings name, such as space admins. Risks above the
appetite always need an administrator. The decision, who made it and the note are kept on the risk.

## The risk matrix

![Risk matrix settings](../images/guide/risk-matrix.png)

There is one matrix for the whole organisation, so scores are comparable across spaces. Administrators set
it up under **Risks > Risk matrix**: the size (such as 5 × 5), the names of the likelihood and impact steps,
the levels with their colours and starting scores, the risk appetite, and who approves accepted risks.
