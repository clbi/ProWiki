# Vendor management

A **Vendor management** space keeps track of third parties through their whole life: selection, due
diligence, follow-up and offboarding. It supports supplier requirements in ISO/IEC 27001 (A.5.19 to A.5.23),
GDPR article 28, the DORA register of information and NIS2 supply chain security.

## What a new space contains

Create a space of type **Vendor management**. It starts with:

- **Vendor**: the vendor register. Fields for services, category, criticality, vendor owner, data processed,
  data location, whether it is an ICT service or supports a critical or important function (DORA),
  substitutability, exit plan, subcontractors, certifications, legal entity, LEI, last assessed and next review.
  The **Vendor lifecycle** workflow goes Proposed, Due diligence, Active, Under review, Offboarding,
  Offboarded (or Rejected). Approving a vendor needs criticality, a vendor owner and an assessment date.
  Answering yes to *Processes personal data on our behalf?* creates a task to sign a data processing agreement.
- **Vendor assessment**: due diligence or a periodic review, as a child of the vendor. Choose the
  questionnaires, record findings, score and outcome. Completing it needs an outcome and a residual risk.
- **Vendor offboarding**: ending a relationship, as a child of the vendor. It cannot be completed until
  access is revoked, data is returned or deleted and the contract is terminated.
- **Risk** and **Task**. Vendor risks show in the risk register (**Vendor risks** in the space menu). Link a
  risk to the vendor with *relates to*, and link controls that mitigate it from the control.
- Pages: a vendor management policy, criticality and tiering, the due diligence and offboarding procedures,
  questionnaires (information security, privacy, business continuity, DORA ICT and NIS2 supply chain), and
  **Registers** with live views: all vendors, critical vendors, the DORA register of information, NIS2
  supply chain, processors and data transfers, and vendor risks.
- Recurring work in the annual wheel: yearly review of critical vendors, a quarterly register check, the
  DORA register of information and a yearly vendor risk review.

Everything can be changed in the space settings. Contracts in a contracts space can be linked to vendors,
and the vendor then shows its contracts.
