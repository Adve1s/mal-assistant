"""The settings of both models. compare.py runs variants of them."""

from dataclasses import dataclass


@dataclass(frozen=True)
class Settings:
    # The first three and linear_weight are also rules for the server (docs/SPEC.md). A change goes there too.
    # Liked: score >= the user's average - margin.
    margin: float = 0.25
    # What a rated anime counts for: 1 + score_weight x (score - the user's average) when it is liked,
    # and other_weight when it isn't. Watching something says more than nothing, whatever the score.
    score_weight: float = 0.25
    other_weight: float = 0.5

    # Users with fewer or more ratings are left out of training.
    min_user_ratings: int = 20
    max_user_ratings: int = 1500

    # Anime with fewer ratings in the training data are left out of the model.
    min_anime_ratings: int = 160

    # Added to the diagonal in EASE. Higher trusts rarely rated anime less.
    regularisation: float = 1000.0

    # Weights kept for each rated anime. The model file takes 3 bytes for each.
    kept_weights: int = 800

    # The score of a candidate is linear_weight x the linear model's score + the net's score. The
    # linear score grows with the length of the list, so the net decides more for short lists.
    linear_weight: float = 6.0

    # The neural net. Most of the training time goes here; with 0 steps there is no net.
    net_steps: int = 14_000
    net_batch: int = 1024
    net_hidden: int = 1024
    net_dropout: float = 0.4
    net_learning_rate: float = 0.004
    # Share of the training lists that are cut down to a short one.
    net_short_lists: float = 0.25
    # An anime scored d above the user's average counts e^(net_score_weight x d) in training.
    net_score_weight: float = 0.5
