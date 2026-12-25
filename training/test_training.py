import json
import tempfile
import unittest
from dataclasses import replace
from pathlib import Path

import numpy as np
import scipy.sparse as sp

import compare
import evaluate
import fixtures
import model
import new_anime
import prepare
import train
from catalogue import Anime, franchises
from settings import Liked, Settings


def anime(id, title="", english="", synonyms=(), start="2020", genres=(), studios=()):
    return Anime(id, title, english, "", list(synonyms), start, 7.0, id, 1000, "tv", "finished_airing", "manga", "pg_13", list(genres), list(studios))


def ratings(rows):
    return sp.csr_matrix(np.array(rows, np.uint8))


class Prepare(unittest.TestCase):
    def test_titles_that_differ_in_punctuation_stay_apart(self):
        catalogue = [anime(1, "K-On!"), anime(2, "K-On!!"), anime(3, "Madoka☆Magica")]
        names = {10: ["K-ON! Season 2", "K-On!!"], 11: ["K-ON!", "K-On!"], 12: ["Madoka★Magica"]}
        self.assertEqual(prepare.match_titles(names, catalogue), {10: 1, 11: 0, 12: 2})

    def test_ambiguous_titles_are_left_out(self):
        catalogue = [anime(1, "Moonlight"), anime(2, "Moonlight"), anime(3, "A", synonyms=["B"]), anime(4, "B")]
        names = {10: ["Moonlight"], 11: ["B"], 12: ["Unknown"], 13: ["!!"]}
        self.assertEqual(prepare.match_titles(names, catalogue), {11: 3})

    def test_unscored_unmatched_and_repeated_ratings(self):
        raw = np.array([[1, 0, 8], [1, 1, 0], [1, 2, 9], [3, 2, 7], [3, 0, 5], [3, 2, 4], [4, 1, 6]])
        column = np.array([1, -1, 0])
        self.assertEqual(prepare._to_matrix(raw, column, 2).toarray().tolist(), [[9, 8], [7, 5]])

    def test_groups_of_users_do_not_overlap(self):
        r = ratings(np.random.default_rng(0).integers(1, 11, (50, 25)))
        groups = prepare.split_users(r, held_out=10)
        self.assertEqual([len(g) for g in groups], [30, 10, 10])
        self.assertEqual(sorted(np.concatenate(groups)), list(range(50)))

    def test_franchises_follow_links_all_the_way(self):
        f = franchises([1, 2, 3, 4], [(1, 2), (3, 2), (4, 99)])
        self.assertEqual(len({f[0], f[1], f[2]}), 1)
        self.assertNotEqual(f[0], f[3])


class LikedRule(unittest.TestCase):
    def liked(self, rows, rule, mal=(0, 0, 0, 0)):
        return model.liked_matrix(ratings(rows), rule, np.array(mal, np.float32)).toarray().tolist()

    def test_limit_is_included(self):
        self.assertEqual(self.liked([[9, 8, 9, 7]], Liked()), [[1, 1, 1, 0]])

    def test_all_10s(self):
        self.assertEqual(self.liked([[10, 10, 0, 10]], Liked()), [[1, 1, 0, 1]])

    def test_correction_expects_more_of_highly_rated_anime(self):
        self.assertEqual(self.liked([[8, 8, 0, 0]], Liked(correction=1), (1, -1, 0, 0)), [[0, 1, 0, 0]])

    def test_users_without_liked_anime_keep_their_row(self):
        self.assertEqual(self.liked([[0, 0, 5, 5], [9, 1, 0, 0]], Liked(margin=-1)), [[0] * 4, [1, 0, 0, 0]])


class Model(unittest.TestCase):
    def test_ease_solves_the_regression_for_each_anime(self):
        x = np.random.default_rng(0).integers(0, 2, (200, 100)).astype(np.float32)
        weights = model.ease(sp.csr_matrix(x), 5.0)
        for target in (0, 70):
            others = np.delete(np.arange(100), target)
            a = x[:, others]
            want = np.linalg.solve(a.T @ a + 5 * np.eye(99), a.T @ x[:, target])
            np.testing.assert_allclose(weights[others, target], want, atol=1e-4)
            self.assertEqual(weights[target, target], 0)

    def test_compress_keeps_the_largest_weights_through_a_file(self):
        weights = np.array([[0, 0.5, -0.9, 0.1], [0.2, 0, 0.1, -0.3], [1, 2, 0, 3], [0, 0, 0, 0]], np.float32)
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / "m"
            model.compress(np.array([5, 6, 7, 70000]), weights, 2).save(path)
            m = model.Model.load(path)
        self.assertEqual(m.ids.tolist(), [5, 6, 7, 70000])
        want = [[0, 0.5, -0.9, 0], [0.2, 0, 0, -0.3], [0, 2, 0, 3], [0, 0, 0, 0]]
        np.testing.assert_allclose(m.matrix().toarray(), want, atol=0.013)

    def test_training_uses_only_training_users_and_well_rated_anime(self):
        # Everyone likes the first two. Only held-out users rated the third. The fourth has no MAL score.
        rows = [[9, 9, 0, 9]] * 10 + [[9, 9, 9, 9]] * 10
        data = prepare.Data(
            ratings(rows), np.arange(10), np.arange(10, 20), np.array([]), np.array([8, 3, 5, 1]),
            np.array([7.0, 7, 7, 0]), np.arange(1, 5), np.arange(4), np.arange(4), "",
        )
        m = model.train(data, Settings(min_user_ratings=1, min_anime_ratings=5, regularisation=1))
        self.assertEqual(m.ids.tolist(), [3, 8])


class Evaluate(unittest.TestCase):
    def test_hide_splits_each_user(self):
        r = ratings(np.random.default_rng(0).integers(1, 11, (3, 40)))
        visible, hidden = evaluate.hide(r)
        self.assertEqual((visible + hidden).toarray().tolist(), r.toarray().tolist())
        self.assertEqual(np.diff(hidden.indptr).tolist(), [10, 10, 10])

    def test_favourites_are_above_average_and_from_new_franchises(self):
        visible = ratings([[8, 6, 0, 0, 0]])
        hidden = ratings([[0, 0, 9, 9, 7]])
        favourites, allowed = evaluate.find_favourites(visible, hidden, np.array([0, 1, 0, 2, 3]))
        self.assertEqual(favourites.tolist(), [[False, False, False, True, False]])
        self.assertEqual(allowed.tolist(), [[False, False, False, True, True]])

    def test_found(self):
        scores = np.array([[5, 4, 3, 2, -np.inf], [5, 4, 3, 2, -np.inf]])
        favourites = np.array([[1, 0, 1, 1, 0], [0, 0, 0, 0, 0]], bool)
        allowed = np.array([[1, 0, 1, 1, 1]] * 2, bool)
        np.testing.assert_equal(evaluate.found(scores, favourites, allowed, top=2), [1, np.nan])
        # An anime outside the model isn't found, even when there is nothing else to pick.
        self.assertEqual(evaluate.found(scores[:1], np.array([[0, 0, 0, 0, 1]], bool), allowed[:1], top=4)[0], 0)


class NewAnime(unittest.TestCase):
    def test_similarity(self):
        s = new_anime.Similarity([
            anime(1, genres=[1, 2], studios=[1]), anime(2, genres=[1, 2], studios=[1]),
            anime(3, genres=[3], studios=[2], start=""), anime(4, genres=[1], start="2030-04"),
        ])
        n = s.between([0], [1, 2, 3], new_anime.Formula(kind=0))[0]
        self.assertAlmostEqual(n[0], 0.5 + 0.2 + 0.1)
        self.assertEqual(n[1], 0)
        # Sharing only the common genre counts for less than half.
        self.assertLess(n[2] - 0.1 * np.exp(-1), 0.25)

    def test_unaired_anime_are_no_candidates(self):
        aired = replace(anime(1, start="2025-02"), list_users=20_000)
        self.assertTrue(new_anime.is_candidate(aired, "2025"))
        self.assertFalse(new_anime.is_candidate(replace(aired, status="not_yet_aired"), "2025"))

    def test_later_parts(self):
        a = [anime(1, start="2020"), anime(2, start="2023-01"), anime(3, start="2023-01"), anime(4, start="2023")]
        self.assertEqual(new_anime.later_parts(a, [0, 0, 1, 1]).tolist(), [False, True, False, False])


class Files(unittest.TestCase):
    def test_fixtures_belong_to_the_model(self):
        made = json.loads(json.dumps(fixtures.make(model.Model.load(train.MODEL))))
        self.assertEqual(made, json.loads(train.FIXTURES.read_text()), "run train.py")

    def test_fixtures_test_what_they_say(self):
        liked = {name: fixtures.liked_entries(entries, Settings().list_liked) for name, entries in fixtures.LISTS.items()}
        self.assertEqual(liked["on the limit"], [5114, 1575, 16498])
        self.assertEqual(liked["all 10s"], [5680, 7791, 4224])
        self.assertEqual(liked["unscored"], [2167, 33352, 32281])
        self.assertEqual(liked["scored but planned"], [457])
        self.assertEqual(liked["not in the model"], [999999999, 19])
        self.assertEqual(liked["nothing liked"], [])

    def test_variants_are_valid(self):
        self.assertEqual(next(iter(compare.read(compare.HERE / "variants.toml").values())), Settings())


if __name__ == "__main__":
    unittest.main()
