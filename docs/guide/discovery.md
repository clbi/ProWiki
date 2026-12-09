# Evaluating ideas

Discovery happens before delivery. Ideas live in an **ideas space**: create a space of type **Ideas** and
add the people who should take part as members (viewers read, editors add and change ideas, admins also
change the scoring and workflow). Ideas are items of the **idea** type, so anyone in the space can add one,
comment on it and attach research, while the scoring keeps the conversation grounded. You can have several
ideas spaces, for example one per product area.

![Ranked ideas in an ideas space](../images/guide/ideas.png)

## Scoring

Each idea type has a scoring model, chosen by a space admin under **Settings > Item types**:

| Model | Score |
|---|---|
| RICE | Reach × Impact × Confidence ÷ Effort |
| ICE | Impact × Confidence × Ease |
| Value / effort | Value ÷ Effort |
| Weighted | Your own criteria and weights, such as 3 × strategic fit + 2 × customer value |

Fill in the inputs on the idea and the score updates. **Ideas** in the space's navigation shows its ideas
in three views:

- **Ranked**: highest score first, with the inputs behind each score.
- **Matrix**: ideas plotted on the two fields the scoring model names, such as value against effort.
- **Funnel**: how many ideas are at each stage of the discovery workflow.

## Screening

Ideas can carry screening questions, shown as a checklist on the idea: *Does it process personal data?
Does it affect security? Is it in regulatory scope?* A yes can create a follow-up item automatically. In
the demo, answering yes to personal data creates a **DPIA** task linked to the idea, so privacy review
happens before anyone writes code.

## Promoting

When an idea is ready for delivery, **Promote** on the idea creates an epic (or another type you choose) in
a product space you pick; you need to be able to create items there. If the idea workflow has an approval step, promotion is offered once the idea is approved.
The idea links to the new item and shows **Promoted to**, so you can always trace delivery work back to the
problem it solves.

## Upgrading from ideas in product spaces

Before ideas were a space type they lived in product spaces. On upgrade they all move to a new space called
**Ideas** (key IDEAS), with their comments, history, links and attachments. Its members are the members of
the spaces the ideas came from, each with their highest role. Ideas get new keys, but an old key such as
PROD-12 still opens the idea.
