# Polls

A **Polls** space is for votes in meetings and workshops, and for surveys people answer when it suits them.
People join on their phone with a QR code or an eight-digit code. Create the space under
**Spaces → New space** and pick *Polls*.

## Make a poll

Open **Polls** in the space, choose **New poll** and add questions:

- **Multiple choice**: pick one or more of the options.
- **Rating**: rate each option on a scale.
- **Risk**: place a risk from the risk register on the risk matrix. **Add risks to score** adds several at once,
  for the inherent risk (before treatment) or the residual risk (after treatment).
- **Free text**: answer in your own words.

![A poll with its questions](../images/guide/polls-edit.png)

Under **Edit** you choose:

- **Pace**: *live*, where everyone answers the question you are on, or *self-paced*, with all questions at once.
- **Who can answer**: people with access to the space, or anyone signed in who has the code. Participants always
  sign in, so nobody votes twice.
- **Anonymous** (the default): nobody sees who answered what. Otherwise the editors of the space do. This cannot
  change once someone has answered. The answers are linked to users in the database, so that people can change them,
  which means that whoever administers the database could look them up.

## Run it live

Open **Present** on the shared screen and choose **Start**. Participants scan the QR code, or go to `/vote` and
enter the code. While they vote the screen shows only how many have answered, so nobody is steered by the others.

![Voting under way](../images/guide/polls-voting.png)

**Show results** stops the voting on the question and shows the result, also on the phones. After a discussion you
can hide it and reopen the voting, so that people can change their answer. Move between questions with the buttons
or the arrow keys. **Close poll** ends it and shows participants all results.

![The result of a multiple choice question](../images/guide/polls-choice.png)

Editors can look at the votes before that, under **Look at votes** on the page of the poll.

## Score risks together

Participants pick likelihood and impact. They see the title of the risk, also when they do not have access to the
risk itself.

<img src="../images/guide/polls-phone.png" alt="Scoring a risk on a phone" width="320">

The result shows how many chose each cell of the matrix, the median, and whether people see the likelihood or
impact differently and should talk it through. **Save to risk** puts the score you agree on in the risk register; it
starts from the median and you can change it first. You need to be allowed to edit the risk. If the risk is
accepted, a new score asks for approval again.

![The group's view of a risk](../images/guide/polls-risk.png)
