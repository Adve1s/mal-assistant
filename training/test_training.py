import contextlib
import io
import json
import math
import tempfile
import unittest
from dataclasses import replace
from datetime import date
from pathlib import Path
from unittest.mock import patch

import numpy as np
import scipy.sparse as sp

import compare
import evaluate
import fixtures
import model
import net
import new_anime
import prepare
import train
from catalogue import Anime, franchises, starts
from settings import Settings


def anime(id, title="", english="", synonyms=(), start="2020", genres=(), studios=()):
    return Anime(id, title, english, "", list(synonyms), start, 7.0, id, 1000, "tv", 12, "finished_airing", "manga", "pg_13", list(genres), list(studios))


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

    def test_starts_follow_links_all_the_way(self):
        a = [anime(1, start="2020-05"), anime(2, start="2021"), anime(3, start="2019-04"), anime(4, start="2020")]
        self.assertEqual(starts(a, [(1, 2), (2, 3), (4, 1), (3, 99)]).tolist(), [False, False, True, False])
        # A prequel made later doesn't count.
        self.assertEqual(starts(a[:2], [(1, 2)]).tolist(), [True, True])

    def test_previews_do_not_block(self):
        series = replace(anime(1, start="2015-01-10"), episodes=22)
        preview = replace(anime(2, start="2014-11-09"), type="special", episodes=1, list_users=499)
        before_both = anime(3, start="2012")
        for change, want in (
            ({}, True),
            ({"start_date": "2014-10-12"}, True),
            ({"start_date": "2014-10-11"}, False),
            ({"start_date": "2014-12"}, False),
            ({"episodes": 2}, False),
            ({"episodes": 0}, False),
            ({"type": "movie"}, False),
            ({"list_users": 500}, False),
            ({"type": "pv", "start_date": "2010"}, True),
            ({"type": "cm", "start_date": "2010"}, True),
            ({"type": "music", "start_date": "2010"}, True),
            ({"type": "unknown", "start_date": "2010"}, False),
        ):
            with self.subTest(change):
                a = [series, replace(preview, **change), before_both]
                self.assertEqual(starts(a, [(1, 2)])[0], want)
                self.assertFalse(starts(a, [(1, 2), (2, 3)])[0])
        self.assertFalse(starts([replace(series, episodes=1), preview], [(1, 2)])[0])
        self.assertTrue(starts([replace(series, episodes=0), preview], [(1, 2)])[0])
        self.assertFalse(starts([replace(series, start_date="2015-01"), preview], [(1, 2)])[0])


class Evidence(unittest.TestCase):
    def matrices(self, rows):
        return [m.toarray().tolist() for m in model.evidence_matrices(ratings(rows), Settings())]

    def test_every_rating_counts_and_higher_scores_count_more(self):
        # The average is 8.25, so 8 is exactly on the limit.
        evidence, liked = self.matrices([[9, 8, 9, 7]])
        self.assertEqual(evidence, [[1.1875, 0.9375, 1.1875, 0.5]])
        self.assertEqual(liked, [[1.1875, 0.9375, 1.1875, 0]])

    def test_all_10s(self):
        self.assertEqual(self.matrices([[10, 10, 0, 10]]), [[[1, 1, 0, 1]]] * 2)

    def test_same_as_for_the_visitor(self):
        entries = [(1, "completed", 9), (2, "completed", 8), (3, "dropped", 2)]
        values = [e["value"] for e in fixtures.evidence_entries(entries, Settings())]
        np.testing.assert_allclose(values, self.matrices([[9, 8, 2]])[0][0], rtol=1e-6)


class Model(unittest.TestCase):
    def test_ease_solves_the_regression_without_the_own_franchise(self):
        x, y = np.random.default_rng(0).integers(0, 3, (2, 200, 100)).astype(np.float32)
        franchise = np.arange(100)
        franchise[[3, 70]] = 5
        weights = model.ease(sp.csr_matrix(x), sp.csr_matrix(y), franchise, 5.0)
        for target, own in ((0, [0]), (70, [3, 5, 70])):
            others = np.delete(np.arange(100), own)
            a = x[:, others]
            want = np.linalg.solve(a.T @ a + 5 * np.eye(len(others)), a.T @ y[:, target])
            np.testing.assert_allclose(weights[others, target], want, atol=1e-4)
            self.assertEqual(weights[own, target].tolist(), [0] * len(own))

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
            np.array([7.0, 7, 7, 0]), np.arange(1, 5), np.arange(4), np.arange(4), np.ones(4, bool), "",
        )
        m = model.train(data, Settings(min_user_ratings=1, min_anime_ratings=5, regularisation=1))
        self.assertEqual(m.ids.tolist(), [3, 8])


class Net(unittest.TestCase):
    def test_learns_from_the_list_and_survives_a_file(self):
        # Half of the users like the first ten anime, and the others the last ten.
        rng = np.random.default_rng(0)
        rows = np.where(rng.random((400, 20)) < 0.6, rng.integers(5, 11, (400, 20)), 0)
        rows[:200, 10:] = rows[200:, :10] = 0
        pickable = np.ones(20, bool)
        pickable[3] = False
        data = prepare.Data(
            ratings(rows), np.arange(400), np.array([]), np.array([]), np.arange(20)[::-1] + 1,
            np.full(20, 7.0), np.arange(1, 21), np.arange(20), np.arange(20), pickable, "",
        )
        settings = Settings(min_user_ratings=1, net_steps=150, net_batch=64, net_hidden=16)
        with contextlib.redirect_stdout(io.StringIO()):
            trained = net.train(data, np.arange(1, 21), settings)
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / "net"
            trained.save(path)
            loaded = net.Net.load(path)
        self.assertEqual(loaded.candidates.tolist(), [i for i in range(1, 21) if i != 17])

        # The formula in the docstring, one number at a time.
        entries = {2: 1.5, 5: 0.0, 11: -0.5}
        size = sum(1 + p * p for p in entries.values()) ** 0.5
        rows = {k: (v[0][:, None] * v[1]).tolist() for k, v in vars(loaded).items() if k in ("watched", "liked", "output")}
        total = [sum(rows["watched"][i][h] + p * rows["liked"][i][h] for i, p in entries.items()) / size for h in range(16)]
        mean = sum(total) / 16
        spread = (sum((v - mean) ** 2 for v in total) / 16 + 1e-5) ** 0.5
        x = [
            (v - mean) / spread * loaded.gain[h] + loaded.shift[h] + loaded.length[h] * (math.log(1 + 6) / 4 - 1)
            for h, v in enumerate(total)
        ]
        want = [sum(o * v / (1 + math.exp(-v)) for o, v in zip(row, x)) + b for row, b in zip(rows["output"], loaded.bias)]
        columns = (list(entries), [0, 3])
        got = loaded.scores(
            sp.csr_matrix(([1.0] * 3, *columns), shape=(1, 20)),
            sp.csr_matrix((list(entries.values()), *columns), shape=(1, 20)),
        )
        np.testing.assert_allclose(got[0], want, atol=1e-4)

        watched = np.zeros((2, 20))
        watched[0, :2] = watched[1, -2:] = 1
        scores = loaded.scores(sp.csr_matrix(watched), sp.csr_matrix(watched))
        # IDs run against the columns: a low ID is one of the last ten.
        self.assertGreater(scores[0, :10].mean(), scores[0, 10:].mean() + 1)
        self.assertGreater(scores[1, 10:].mean(), scores[1, :10].mean() + 1)


class Evaluate(unittest.TestCase):
    def test_shorten(self):
        r = ratings(np.random.default_rng(0).integers(1, 11, (3, 40)))
        visible, hidden = evaluate.shorten(r, 5)
        self.assertEqual(np.diff(visible.indptr).tolist(), [5, 5, 5])
        self.assertEqual((visible + hidden).toarray().tolist(), r.toarray().tolist())

    def test_hide_keeps_franchises_whole(self):
        r = ratings(np.random.default_rng(0).integers(1, 11, (3, 40)))
        franchise = np.arange(40) // 2
        visible, hidden = evaluate.hide(r, franchise)
        self.assertEqual((visible + hidden).toarray().tolist(), r.toarray().tolist())
        for a, b in zip(visible, hidden):
            self.assertEqual(len(set(franchise[b.indices])), 5)
            self.assertFalse(set(franchise[a.indices]) & set(franchise[b.indices]))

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

    def test_found_picks_one_for_each_franchise(self):
        franchises = evaluate.Franchises(np.array([1, 0, 1, 2]))
        favourites, allowed = np.array([[1, 0, 1, 1]], bool), np.ones((1, 4), bool)
        with patch.object(evaluate, "TOP", 2):
            # Both of franchise 1 are favourites, but only its best is a pick. The next is the 1 from 0.
            self.assertEqual(franchises.found(np.array([[5.0, 3, 4, 2]]), favourites, allowed)[0], 0.5)
            # The best of franchise 1 isn't a favourite.
            favourites[0, 0] = False
            self.assertEqual(franchises.found(np.array([[5.0, 1, 4, 2]]), favourites, allowed)[0], 0.5)

    def test_top_favourites(self):
        # The average is 7 and the standard deviation 1.
        visible, hidden = ratings([[8, 6, 0, 0]]), ratings([[0, 0, 8, 7]])
        self.assertEqual(evaluate.top_favourites(visible, hidden).tolist(), [[False, False, True, False]])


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

    def test_missing_details_are_not_similar(self):
        a = replace(anime(1), source="", rating="")
        s = new_anime.Similarity([a, replace(a, id=2, type="ona"), replace(a, id=3, type="movie", source="manga")])
        self.assertAlmostEqual(s.between([0], [1], new_anime.Formula(year=0))[0, 0], 0)

    def test_unaired_anime_are_no_candidates(self):
        aired = replace(anime(1, start="2025-02"), list_users=20_000)
        self.assertTrue(new_anime.is_candidate(aired, "2025"))
        self.assertFalse(new_anime.is_candidate(replace(aired, status="not_yet_aired"), "2025"))

    def test_anime_without_a_score_are_no_candidates(self):
        aired = replace(anime(1, start="2025-02"), list_users=20_000)
        self.assertFalse(new_anime.is_candidate(replace(aired, score=0), "2025"))

    def test_older_anime_need_more_list_users(self):
        today = date(2026, 12, 27)
        days = [new_anime.days_since(d, today) for d in ("2026-09-18", "2025-11-22", "2026-12-20", "2026-11-27", "2026-11", "2026")]
        self.assertEqual(days, [100, 400, 7, 30, 56, 360])
        got = new_anime.list_users_for_age(np.full(6, 10_000), np.array(days), 0.75)
        np.testing.assert_allclose(got, np.log(10_000 / np.power([100, 400, 90, 90, 90, 360], 0.75)))

    def test_taste_compares_with_a_typical_visitor(self):
        # Standardised, the user's scores are 1, 1, -1, -1 and the typical ones 1, -1, 1, -1.
        scores, typical = np.array([[3.0, 3, 1, 1]]), np.array([[9.0, 5, 9, 5]])
        near = np.array([[0.9, 0.8, 0, 0], [0, 0, 0.9, 0.8], [0, 0.5, 0.1, 0]])
        self.assertEqual(new_anime.tastes(scores, typical, near, 2).tolist(), [[1, -1, 0]])
        self.assertEqual(new_anime.tastes(scores, typical, near, 1).tolist(), [[0, -2, 2]])


class Files(unittest.TestCase):
    def test_fixtures_belong_to_the_model(self):
        made = json.loads(json.dumps(fixtures.make(model.Model.load(train.MODEL), net.Net.load(train.NET))))
        self.assert_close(made, json.loads(train.FIXTURES.read_text()))

    def assert_close(self, a, b):
        if isinstance(a, float):
            self.assertAlmostEqual(a, b, delta=0.0002, msg="run train.py")
        elif isinstance(a, (dict, list)):
            self.assertEqual(len(a), len(b), "run train.py")
            for k in a if isinstance(a, dict) else range(len(a)):
                self.assert_close(a[k], b[k])
        else:
            self.assertEqual(a, b, "run train.py")

    def test_fixtures_test_what_they_say(self):
        liked = {
            name: [e["id"] for e in fixtures.evidence_entries(entries, Settings()) if e["liked"]]
            for name, entries in fixtures.LISTS.items()
        }
        self.assertEqual(liked["on the limit"], [5114, 1575, 16498])
        self.assertEqual(liked["all 10s"], [5680, 7791, 4224])
        self.assertEqual(liked["unscored"], [2167, 33352, 32281])
        self.assertEqual(liked["some unscored"], [1, 19, 457, 9253])
        self.assertEqual(liked["scored but planned"], [457])
        self.assertEqual(liked["not in the model"], [999999999, 19])
        self.assertEqual(liked["nothing liked"], [])

    def test_variants_are_valid(self):
        self.assertTrue(compare.read(compare.HERE / "variants.toml"))


if __name__ == "__main__":
    unittest.main()
