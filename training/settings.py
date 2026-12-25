"""The settings of the ratings model. compare.py runs variants of them."""

from dataclasses import dataclass


@dataclass(frozen=True)
class Liked:
    """Liked: score >= the user's average + correction x (MAL score - average MAL score) - margin."""

    margin: float = 0.25
    correction: float = 0.0

    def threshold(self, average, relative_mal_score):
        return average + self.correction * relative_mal_score - self.margin


@dataclass(frozen=True)
class Settings:
    # What counts as liked in the training data, and in the list of the visitor who gets picks.
    # The second is a product rule (docs/SPEC.md), so a change to it also goes there.
    train_margin: float = 0.25
    train_correction: float = 0.0
    list_margin: float = 0.25
    list_correction: float = 0.0

    # Users with fewer or more ratings are left out of training.
    min_user_ratings: int = 20
    max_user_ratings: int = 1500

    # Anime with fewer ratings in the training data are left out of the model.
    min_anime_ratings: int = 160

    # Added to the diagonal in EASE. Higher trusts rarely rated anime less.
    regularisation: float = 400.0

    # Weights kept for each liked anime. The model file takes 3 bytes for each.
    kept_weights: int = 800

    @property
    def train_liked(self):
        return Liked(self.train_margin, self.train_correction)

    @property
    def list_liked(self):
        return Liked(self.list_margin, self.list_correction)
