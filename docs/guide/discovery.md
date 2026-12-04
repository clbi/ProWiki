# Evaluating ideas

Discovery happens before delivery. Ideas are items of the **idea** type in a product space, so anyone can
add one, comment on it and attach research, while the scoring keeps the conversation grounded.

![Ranked ideas across spaces](../images/guide/ideas.png)

## Scoring

Each idea type has a scoring model, chosen by a space admin under **Settings > Item types**:

| Model | Score |
|---|---|
| RICE | Reach × Impact × Confidence ÷ Effort |
| ICE | Impact × Confidence × Ease |
| Value / effort | Value ÷ Effort |
| Weighted | Your own criteria and weights, such as 3 × strategic fit + 2 × customer value |

Fill in the inputs on the idea and the score updates. **Ideas** in the left menu shows ideas from every
space you can see, in three views:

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
the same space. If the idea workflow has an approval step, promotion is offered once the idea is approved.
The idea links to the new item and shows **Promoted to**, so you can always trace delivery work back to the
problem it solves.
